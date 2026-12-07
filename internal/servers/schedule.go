package servers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/robfig/cron/v3"
)

// DefaultBackupSchedule: every night at 4:00.
const DefaultBackupSchedule = "0 4 * * *"

const (
	defaultBackupKeep = 7
	maxBackupKeep     = 100
	schedulerEvery    = time.Minute
	// busyGrace: how long a due backup waits for a starting or stopping server
	// before it is recorded as failed.
	busyGrace = 30 * time.Minute
)

// ValidateSchedule checks a backup schedule: spec is "" (disabled) or a
// standard 5-field cron expression; keep is how many automatic backups stay.
func ValidateSchedule(spec string, keep int) error {
	if spec != "" {
		if _, err := cron.ParseStandard(spec); err != nil {
			return FieldError{"spec", "schedule_invalid"}
		}
	}
	if keep < 1 || keep > maxBackupKeep {
		return FieldError{"keep", "keep_invalid"}
	}
	return nil
}

// NextRuns returns the next n times spec fires after after (none if disabled).
func NextRuns(spec string, after time.Time, n int) []time.Time {
	out := []time.Time{}
	if spec == "" {
		return out
	}
	sched, err := cron.ParseStandard(spec)
	if err != nil {
		return out
	}
	t := after
	for range n {
		t = sched.Next(t)
		if t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out
}

func (s *Service) location() *time.Location {
	if s.Location != nil {
		return s.Location
	}
	return time.Local
}

// UpdateSchedule changes a server's automatic backups. The new schedule
// starts from now: saving it never triggers a backup by itself.
func (s *Service) UpdateSchedule(ctx context.Context, id, spec string, keep int) error {
	if _, err := s.load(ctx, id); err != nil {
		return err
	}
	if err := ValidateSchedule(spec, keep); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET backup_schedule = ?, backup_keep = ?, backup_last_slot = ? WHERE id = ?`,
		spec, keep, s.now().UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return err
	}
	s.record(ctx, "server.backup_schedule", id, map[string]any{"spec": spec, "keep": keep})
	return nil
}

// RunScheduler makes the automatic backups until ctx ends: once at launch
// (catching up a slot missed while Warden or the machine was off), then
// every minute.
func (s *Service) RunScheduler(ctx context.Context) {
	t := time.NewTicker(schedulerEvery)
	defer t.Stop()
	for {
		s.schedulerTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) schedulerTick(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, backup_schedule, backup_last_slot FROM servers WHERE backup_schedule != ''`)
	if err != nil {
		s.taskTick(ctx, s.now().In(s.location()))
		return
	}
	type due struct {
		id, spec string
		last     sql.NullString
	}
	var all []due
	for rows.Next() {
		var d due
		if rows.Scan(&d.id, &d.spec, &d.last) == nil {
			all = append(all, d)
		}
	}
	_ = rows.Close()
	now := s.now().In(s.location())
	for _, d := range all {
		if ctx.Err() != nil {
			return
		}
		s.scheduleOne(ctx, d.id, d.spec, d.last, now)
	}
	s.taskTick(ctx, now)
}

func (s *Service) scheduleOne(ctx context.Context, id, spec string, last sql.NullString, now time.Time) {
	setSlot := func(t time.Time) {
		_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET backup_last_slot = ? WHERE id = ?`, t.UTC().Format(time.RFC3339Nano), id)
	}
	if !last.Valid {
		setSlot(now) // server from before J3: start counting now, no catch-up
		return
	}
	from, err := time.Parse(time.RFC3339Nano, last.String)
	if err != nil {
		setSlot(now)
		return
	}
	sched, err := cron.ParseStandard(spec)
	if err != nil {
		return
	}
	// The latest slot not handled yet; missed slots collapse into one.
	var slot time.Time
	for t, n := sched.Next(from.In(s.location())), 0; !t.IsZero() && !t.After(now) && n < 100000; t, n = sched.Next(t), n+1 {
		slot = t
	}
	if slot.IsZero() {
		return
	}
	if !s.ranSinceLastBackup(ctx, id) {
		setSlot(slot)
		return // nothing changed since the last backup: keep the older ones
	}
	_, err = s.Backup(ctx, id, BackupAuto, "")
	if errors.Is(err, ErrBusy) {
		// Starting or stopping (typically reconciliation right after a reboot):
		// keep the slot pending and retry on the next ticks, for a while.
		first, waiting := s.schedBusy[id]
		if !waiting {
			if s.schedBusy == nil {
				s.schedBusy = map[string]time.Time{}
			}
			s.schedBusy[id] = now
			return
		}
		if now.Sub(first) < busyGrace {
			return
		}
	}
	delete(s.schedBusy, id)
	setSlot(slot)
	if err != nil {
		var code string
		switch {
		case errors.Is(err, ErrDiskFull):
			code = "disk_full"
		case errors.Is(err, ErrBusy):
			code = "server_busy"
		case errors.Is(err, ErrBackupRunning):
			code = "backup_running"
		default:
			_, _ = fmt.Fprintf(os.Stderr, "scheduled backup %s: %v\n", id, err)
			return // already recorded by the backup
		}
		s.event(ctx, id, EventBackupFailed, map[string]any{"kind": BackupAuto, "reason": code})
	}
}

// ranSinceLastBackup reports whether the server ran after its last backup
// (true if it has none).
func (s *Service) ranSinceLastBackup(ctx context.Context, id string) bool {
	var lastBackup, lastRun sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT MAX(created_at) FROM backups WHERE server_id = ? AND kind != 'deleted'`, id).Scan(&lastBackup)
	if !lastBackup.Valid {
		return true
	}
	_ = s.DB.QueryRowContext(ctx, `SELECT last_running_at FROM servers WHERE id = ?`, id).Scan(&lastRun)
	if !lastRun.Valid {
		return false
	}
	b, err1 := time.Parse(time.RFC3339Nano, lastBackup.String)
	r, err2 := time.Parse(time.RFC3339Nano, lastRun.String)
	return err1 == nil && err2 == nil && r.After(b)
}
