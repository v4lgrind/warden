package servers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	maxTaskWarnings  = 5
	minTaskWarning   = 5    // seconds
	maxTaskWarning   = 3600 // seconds
	maxTaskCommand   = 1000
	maxTaskText      = 256
	maxTaskOutput    = 500
	taskLead         = time.Minute // a runner starts this long before its first warning
	delayPlaceholder = "{delay}"
)

// Task is a restart or a command run on a schedule. Warnings are said in the
// game, in seconds before the slot.
type Task struct {
	ID          int64      `json:"id"`
	Action      string     `json:"action"` // restart | command
	Command     string     `json:"command"`
	Schedule    string     `json:"schedule"`
	Warnings    []int      `json:"warnings"`
	WarningText string     `json:"warningText"`
	Lang        string     `json:"lang"`
	Enabled     bool       `json:"enabled"`
	Next        *time.Time `json:"next"`
}

// defaultWarning is said before a restart when the admin wrote no text.
var defaultWarning = map[string]string{
	"fr": "Le serveur redémarre dans {delay}.",
	"en": "The server restarts in {delay}.",
}

// formatDelay writes a warning delay the way players read it.
func formatDelay(sec int, lang string) string {
	plural := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	en := lang == "en"
	switch {
	case sec%3600 == 0:
		if en {
			return plural(sec/3600, "hour", "hours")
		}
		return plural(sec/3600, "heure", "heures")
	case sec%60 == 0:
		return plural(sec/60, "minute", "minutes")
	case en:
		return plural(sec, "second", "seconds")
	}
	return plural(sec, "seconde", "secondes")
}

// normalize checks t and puts it in its stored form.
func (t *Task) normalize() error {
	t.Schedule = strings.TrimSpace(t.Schedule)
	if _, err := cron.ParseStandard(t.Schedule); err != nil {
		return FieldError{"schedule", "schedule_invalid"}
	}
	switch t.Action {
	case "restart":
		t.Command = ""
	case "command":
		t.Command = strings.TrimPrefix(strings.TrimSpace(t.Command), "/")
		if !validGameText(t.Command, maxTaskCommand) {
			return FieldError{"command", "command_invalid"}
		}
	default:
		return FieldError{"action", "action_invalid"}
	}
	if t.Warnings == nil {
		t.Warnings = []int{}
	}
	if len(t.Warnings) > maxTaskWarnings {
		return FieldError{"warnings", "warnings_invalid"}
	}
	seen := map[int]bool{}
	for _, w := range t.Warnings {
		if w < minTaskWarning || w > maxTaskWarning || seen[w] {
			return FieldError{"warnings", "warnings_invalid"}
		}
		seen[w] = true
	}
	slices.SortFunc(t.Warnings, func(a, b int) int { return b - a }) // earliest warning first
	if t.WarningText != "" && (!validGameText(t.WarningText, maxTaskText) || !strings.Contains(t.WarningText, delayPlaceholder)) {
		return FieldError{"warningText", "warning_text_invalid"}
	}
	if t.Lang != "en" {
		t.Lang = "fr"
	}
	return nil
}

// warningText is what is said with delay sec ("" when nothing is said).
func (t Task) warningText(sec int) string {
	text := t.WarningText
	if text == "" {
		if t.Action != "restart" {
			return ""
		}
		text = defaultWarning[t.Lang]
	}
	return strings.ReplaceAll(text, delayPlaceholder, formatDelay(sec, t.Lang))
}

const taskColumns = `id, action, command, schedule, warnings, warning_text, lang, enabled`

func scanTask(row interface{ Scan(...any) error }) (Task, error) {
	var t Task
	var warnings string
	if err := row.Scan(&t.ID, &t.Action, &t.Command, &t.Schedule, &warnings, &t.WarningText, &t.Lang, &t.Enabled); err != nil {
		return Task{}, err
	}
	if json.Unmarshal([]byte(warnings), &t.Warnings) != nil || t.Warnings == nil {
		t.Warnings = []int{}
	}
	return t, nil
}

func (s *Service) withNext(t Task) Task {
	if !t.Enabled {
		return t
	}
	if runs := NextRuns(t.Schedule, s.now().In(s.location()), 1); len(runs) == 1 {
		t.Next = &runs[0]
	}
	return t
}

// Tasks lists a server's scheduled tasks, oldest first.
func (s *Service) Tasks(ctx context.Context, id string) ([]Task, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks WHERE server_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s.withNext(t))
	}
	return out, rows.Err()
}

// SaveTask creates (t.ID == 0) or changes a scheduled task. A saved task
// starts counting from now: saving never runs it.
func (s *Service) SaveTask(ctx context.Context, id string, t Task) (Task, error) {
	if _, err := s.load(ctx, id); err != nil {
		return Task{}, err
	}
	if err := t.normalize(); err != nil {
		return Task{}, err
	}
	warnings, _ := json.Marshal(t.Warnings)
	now := s.now().UTC().Format(time.RFC3339Nano)
	if t.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO scheduled_tasks(server_id, action, command, schedule, warnings, warning_text, lang, enabled, created_at, last_slot)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, t.Action, t.Command, t.Schedule, string(warnings), t.WarningText, t.Lang, t.Enabled, now, now)
		if err != nil {
			return Task{}, err
		}
		t.ID, _ = res.LastInsertId()
		s.record(ctx, "server.task", id, map[string]any{"action": "add", "taskId": t.ID})
		return s.withNext(t), nil
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE scheduled_tasks SET action = ?, command = ?, schedule = ?, warnings = ?, warning_text = ?, lang = ?, enabled = ?, last_slot = ?
		WHERE id = ? AND server_id = ?`, t.Action, t.Command, t.Schedule, string(warnings), t.WarningText, t.Lang, t.Enabled, now, t.ID, id)
	if err != nil {
		return Task{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Task{}, ErrNotFound
	}
	s.record(ctx, "server.task", id, map[string]any{"action": "update", "taskId": t.ID})
	return s.withNext(t), nil
}

// RemoveTask deletes a scheduled task.
func (s *Service) RemoveTask(ctx context.Context, id string, tid int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM scheduled_tasks WHERE id = ? AND server_id = ?`, tid, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.record(ctx, "server.task", id, map[string]any{"action": "remove", "taskId": tid})
	return nil
}

type dueTask struct {
	Task
	serverID string
	last     sql.NullString
}

// taskTick starts a runner for each enabled task whose next slot is close
// enough for its first warning. Missed slots are not caught up.
func (s *Service) taskTick(ctx context.Context, now time.Time) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+taskColumns+`, server_id, last_slot FROM scheduled_tasks WHERE enabled = 1`)
	if err != nil {
		return
	}
	var all []dueTask
	for rows.Next() {
		var d dueTask
		var warnings string
		if rows.Scan(&d.ID, &d.Action, &d.Command, &d.Schedule, &warnings, &d.WarningText, &d.Lang, &d.Enabled, &d.serverID, &d.last) == nil {
			_ = json.Unmarshal([]byte(warnings), &d.Warnings)
			all = append(all, d)
		}
	}
	_ = rows.Close()
	for _, d := range all {
		from := now.Add(-schedulerEvery) // a slot within the last tick still runs; older ones are gone
		if !d.last.Valid {
			_, _ = s.DB.ExecContext(ctx, `UPDATE scheduled_tasks SET last_slot = ? WHERE id = ?`, now.UTC().Format(time.RFC3339Nano), d.ID)
			continue
		}
		if last, err := time.Parse(time.RFC3339Nano, d.last.String); err == nil && last.After(from) {
			from = last
		}
		sched, err := cron.ParseStandard(d.Schedule)
		if err != nil {
			continue
		}
		slot := sched.Next(from.In(s.location()))
		lead := taskLead
		if len(d.Warnings) > 0 {
			lead += time.Duration(slices.Max(d.Warnings)) * time.Second
		}
		if slot.IsZero() || slot.Sub(now) > lead {
			continue
		}
		key := fmt.Sprintf("%d@%d", d.ID, slot.Unix())
		s.mu.Lock()
		if s.taskRuns[key] {
			s.mu.Unlock()
			continue
		}
		if s.taskRuns == nil {
			s.taskRuns = map[string]bool{}
		}
		s.taskRuns[key] = true
		s.mu.Unlock()
		s.jobs.Add(1)
		go func() {
			defer s.jobs.Done()
			defer func() {
				s.mu.Lock()
				delete(s.taskRuns, key)
				s.mu.Unlock()
			}()
			s.runTask(context.WithoutCancel(ctx), ctx, d, slot)
		}()
	}
}

// waitUntil waits for t on Warden's clock; false if stop ended first.
func (s *Service) waitUntil(stop context.Context, t time.Time) bool {
	d := t.Sub(s.now())
	if d <= 0 {
		return true
	}
	select {
	case <-stop.Done():
		return false
	case <-s.delay(d):
		return true
	}
}

// stillScheduled re-reads the task: it may have been changed or removed
// while its runner waited.
func (s *Service) stillScheduled(ctx context.Context, d dueTask) bool {
	t, err := scanTask(s.DB.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM scheduled_tasks WHERE id = ?`, d.ID))
	return err == nil && t.Enabled && t.Schedule == d.Schedule && t.Action == d.Action && t.Command == d.Command
}

// A scheduled restart succeeds once the server answers again; a modded
// server may take minutes to start (the health check allows 5).
const (
	restartPollEvery = 10 * time.Second
	restartPolls     = 90 // 15 minutes
)

var errNotBack = errors.New("servers: server did not come back after a scheduled restart")

// backOnline waits for the restart job to finish, then for the server to be
// online. It gives up after 15 minutes, or when Warden stops.
func (s *Service) backOnline(stop context.Context, id string) bool {
	s.mu.Lock()
	j := s.ops[id]
	s.mu.Unlock()
	if j != nil {
		select {
		case <-j.done:
		case <-stop.Done():
			return false
		}
	}
	for range restartPolls {
		if _, ok := s.isOnline(stop, id); ok {
			return true
		}
		select {
		case <-stop.Done():
			return false
		case <-s.delay(restartPollEvery):
		}
	}
	_, ok := s.isOnline(stop, id)
	return ok
}

func (s *Service) isOnline(ctx context.Context, id string) (string, bool) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return "gone", false
	}
	st, err := s.stateOf(ctx, sv)
	if err != nil {
		return "unknown", false
	}
	return st, st == StateOnline
}

// runTask warns the players, then runs the task at slot.
func (s *Service) runTask(ctx, stop context.Context, d dueTask, slot time.Time) {
	for _, w := range d.Warnings {
		at := slot.Add(-time.Duration(w) * time.Second)
		if s.now().After(at.Add(schedulerEvery)) {
			continue // too late for this one (saved or started late)
		}
		if !s.waitUntil(stop, at) {
			return
		}
		if text := d.warningText(w); text != "" {
			if _, ok := s.isOnline(ctx, d.serverID); ok && s.stillScheduled(ctx, d) {
				_, _ = s.rcon(ctx, d.serverID, "say "+text)
			}
		}
	}
	if !s.waitUntil(stop, slot) || !s.stillScheduled(ctx, d) {
		return
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE scheduled_tasks SET last_slot = ? WHERE id = ?`, slot.UTC().Format(time.RFC3339Nano), d.ID)
	if state, ok := s.isOnline(ctx, d.serverID); !ok {
		s.event(ctx, d.serverID, EventTaskSkipped, map[string]any{"taskId": d.ID, "action": d.Action, "state": state})
		return
	}
	var out string
	var err error
	if d.Action == "restart" {
		err = s.restart(ctx, d.serverID, false)
		if err == nil && !s.backOnline(stop, d.serverID) {
			if stop.Err() != nil {
				return
			}
			err = errNotBack
		}
	} else {
		out, err = s.rcon(ctx, d.serverID, d.Command)
	}
	if err != nil {
		code := "rcon_failed"
		switch {
		case errors.Is(err, ErrBusy), errors.Is(err, ErrBackupRunning):
			code = "server_busy"
		case errors.Is(err, ErrNotFound):
			code = "not_found"
		case errors.Is(err, errNotBack):
			code = "not_back"
		}
		s.event(ctx, d.serverID, EventTaskFailed, map[string]any{"taskId": d.ID, "action": d.Action, "error": code})
		return
	}
	details := map[string]any{"taskId": d.ID, "action": d.Action}
	if d.Action == "command" {
		details["command"] = d.Command
		details["output"] = clipRunes(strings.TrimSpace(out), maxTaskOutput)
	}
	s.event(ctx, d.serverID, EventTaskDone, details)
}
