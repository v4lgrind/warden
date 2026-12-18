package servers

import (
	"errors"
	"warden/internal/imagelog"

	"bufio"
	"context"
	"database/sql"
	"io/fs"
	"slices"
	"strings"
	"time"

	"warden/internal/console"
	"warden/internal/docker"
)

const (
	defaultSweepEvery = 30 * time.Second
	expectStopFor     = 2 * time.Minute
	crashLogLines     = 50
	imageLogLines     = 400 // the image failed: its stack trace can push the cause past crashLogLines
)

// Supervise watches Warden's containers until ctx ends: it restarts crashed
// or frozen servers (crash policy), records what happened and keeps the
// bookkeeping the rest of Warden relies on (last seen healthy or running).
// It reacts to Docker events and also checks every server periodically, so a
// missed event (lost connection) only delays a decision.
func (s *Service) Supervise(ctx context.Context) {
	every := s.SweepEvery
	if every == 0 {
		every = defaultSweepEvery
	}
	sweep := time.NewTicker(every)
	defer sweep.Stop()
	backoff := time.Second
	for ctx.Err() == nil {
		events, err := s.Engine.Events(ctx)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			backoff = min(2*backoff, 30*time.Second)
			continue
		}
		backoff = time.Second
		s.sweep(ctx)
	stream:
		for {
			select {
			case <-ctx.Done():
				return
			case <-sweep.C:
				s.sweep(ctx)
			case ev, ok := <-events:
				if !ok {
					break stream // connection lost: resubscribe
				}
				if id, ok := strings.CutPrefix(ev.Name, "warden-"); ok {
					s.observe(ctx, id)
				}
			}
		}
	}
}

func (s *Service) sweep(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM servers`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		s.observe(ctx, id)
	}
}

// observe applies the crash policy to one server. Only servers in the
// servers table are looked at: other containers are never touched.
func (s *Service) observe(ctx context.Context, id string) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return
	}
	st, err := s.Engine.Inspect(ctx, containerName(id))
	if err != nil || !st.Exists {
		return
	}
	now := s.now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	if st.Running {
		q := `UPDATE servers SET last_running_at = ? WHERE id = ?`
		if st.Health == "healthy" {
			q = `UPDATE servers SET last_running_at = ?1, healthy_at = ?1 WHERE id = ?2`
		}
		_, _ = s.DB.ExecContext(ctx, q, stamp, id)
		if st.Health == "healthy" {
			s.noteStart(ctx, sv, st.StartedAt)
		}
	}
	if st.Running {
		s.ensureLogWatch(ctx, id, st.StartedAt)
	} else {
		s.stopLogWatch(id)
	}
	s.checkCrashReports(ctx, id, st.StartedAt)
	obs := observation{Now: now, St: st, Attempts: sv.CrashAttempts}
	if !st.Running {
		if st.FinishedAt.IsZero() || s.exitSeen(ctx, id, st.FinishedAt) {
			return
		}
		obs.Expected = s.takeExpected(id)
		if !obs.Expected && s.transition(id) != "" {
			return // an operation is under way; decide once it is over
		}
		s.markExitSeen(ctx, id, st.FinishedAt)
		if !obs.Expected && st.ExitCode == 0 {
			obs.StartFailed = slices.ContainsFunc(s.logTail(ctx, id, st.StartedAt, crashLogLines), func(l string) bool {
				return strings.HasSuffix(l, "]: Failed to start the minecraft server")
			})
		}
		if !obs.Expected && !st.OOMKilled && st.ExitCode != 0 {
			// The log text only names what failed; the exit before Minecraft
			// opened its log is what tells an image failure from a crash.
			started := s.minecraftStarted(id, st.StartedAt)
			tail := crashLogLines
			if !started {
				tail = imageLogLines // only the image wrote: its stack trace can hide the cause
			}
			if f, ok := imagelog.Classify(s.logTail(ctx, id, st.StartedAt, tail)); ok {
				obs.Image = &f
			} else if !started {
				obs.Image = &imagelog.Failure{Code: imagelog.SetupFailed}
			}
		}
	} else {
		if s.transition(id) != "" {
			return
		}
		obs.EverHealthy = st.Health == "healthy" || s.everHealthy(ctx, id, st.StartedAt)
		if !obs.EverHealthy {
			_, obs.CrashReportAt = s.crashReportSince(id, st.StartedAt)
		}
	}
	w := s.watchOf(id)
	s.mu.Lock() // views read w.unhealthySince
	v := w.decide(obs)
	s.mu.Unlock()
	s.act(ctx, sv, st, v)
}

func (s *Service) act(ctx context.Context, sv Server, st docker.State, v verdict) {
	id := sv.ID
	switch v.Kind {
	case verdictRelaunch, verdictFreeze:
		attempt := sv.CrashAttempts + 1
		s.recordCrash(ctx, id, st, v.Cause, attempt)
		_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET crash_attempts = ? WHERE id = ?`, attempt, id)
		image, rcon, err := s.imageAndRcon(ctx, sv)
		if err != nil {
			return
		}
		freeze := v.Kind == verdictFreeze
		s.runJob(id, StateStarting, func(bg context.Context) {
			if freeze {
				s.expectStop(id)
				_ = s.Engine.Stop(context.WithoutCancel(bg), containerName(id), stopTimeout)
			}
			select {
			case <-bg.Done():
				return // the admin did something else meanwhile
			case <-s.delay(v.Delay):
			}
			s.setLastError(bg, id, "")
			s.provisionAndStart(bg, sv, image, rcon)
		})
	case verdictImageFailed:
		details := map[string]any{"cause": v.Cause, "code": v.Image.Code, "subject": v.Image.Subject, "logTail": s.logTail(ctx, id, st.StartedAt, crashLogLines)}
		if v.Image.Needs != "" {
			details["needs"] = v.Image.Needs
		}
		if len(v.Image.Files) > 0 {
			details["files"] = v.Image.Files
		}
		s.setLastError(ctx, id, v.Cause)
		if ev := s.event(ctx, id, EventImageFailed, details); ev != 0 {
			_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET crash_unseen_event = ? WHERE id = ?`, ev, id)
		}
	case verdictGiveUp:
		s.event(ctx, id, EventGaveUp, map[string]any{"cause": v.Cause, "attempts": MaxCrashAttempts})
		s.setLastError(ctx, id, v.Cause)
		if st.Running { // frozen: do not leave it eating CPU
			s.runJob(id, StateStopping, func(bg context.Context) {
				s.expectStop(id)
				_ = s.Engine.Stop(context.WithoutCancel(bg), containerName(id), stopTimeout)
			})
		}
	case verdictInGame:
		s.setDesired(ctx, id, "stopped")
		s.event(ctx, id, EventStoppedInGame, nil)
	case verdictSlow:
		s.event(ctx, id, EventSlowStart, map[string]any{"since": st.StartedAt.UTC().Format(time.RFC3339)})
	case verdictReset:
		_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET crash_attempts = 0 WHERE id = ?`, id)
	}
}

// recordCrash stores the crash with the end of the log and the crash report,
// and shows it on the server page until the admin marks it seen.
func (s *Service) recordCrash(ctx context.Context, id string, st docker.State, cause string, attempt int) {
	details := map[string]any{"cause": cause, "attempt": attempt, "maxAttempts": MaxCrashAttempts, "logTail": s.logTail(ctx, id, st.StartedAt, crashLogLines)}
	if r, _ := s.crashReportSince(id, st.StartedAt); r != "" {
		details["crashReport"] = r
	}
	if ev := s.event(ctx, id, EventCrash, details); ev != 0 {
		_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET crash_unseen_event = ? WHERE id = ?`, ev, id)
	}
}

// logTail returns the end of the output of the run started at startedAt:
// an earlier run's messages must not explain this exit.
func (s *Service) logTail(ctx context.Context, id string, startedAt time.Time, tail int) []string {
	rc, err := s.Engine.LogsSince(ctx, containerName(id), startedAt, tail)
	if err != nil {
		return []string{}
	}
	defer func() { _ = rc.Close() }()
	lines := []string{}
	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if l := console.Clean(sc.Text()); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

// crashReportSince names the newest crash report written since the server
// started, and when it was written.
func (s *Service) crashReportSince(id string, since time.Time) (string, time.Time) {
	root, err := s.dataRoot(id)
	if err != nil {
		return "", time.Time{}
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), "crash-reports")
	if err != nil {
		return "", time.Time{}
	}
	var best string
	var bestAt time.Time
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().After(since) {
			continue
		}
		if info.ModTime().After(bestAt) {
			best, bestAt = "crash-reports/"+e.Name(), info.ModTime()
		}
	}
	return best, bestAt
}

// CrashSeen hides the crash notice of a server.
func (s *Service) CrashSeen(ctx context.Context, id string) error {
	if _, err := s.load(ctx, id); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET crash_unseen_event = NULL WHERE id = ?`, id)
	return err
}

func (s *Service) delay(d time.Duration) <-chan time.Time {
	if s.Delay != nil {
		return s.Delay(d)
	}
	return time.After(d)
}

// expectStop tells the supervisor that the next exit of the server is asked for.
func (s *Service) expectStop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expected == nil {
		s.expected = map[string]time.Time{}
	}
	s.expected[id] = time.Now().Add(expectStopFor)
}

func (s *Service) takeExpected(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.expected[id]
	delete(s.expected, id)
	return ok && time.Now().Before(until)
}

func (s *Service) watchOf(id string) *watch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.watches == nil {
		s.watches = map[string]*watch{}
	}
	w, ok := s.watches[id]
	if !ok {
		w = &watch{}
		s.watches[id] = w
	}
	return w
}

// unhealthySince is when the supervisor first saw the server unhealthy (fallback if unknown).
func (s *Service) unhealthySince(id string, fallback time.Time) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := s.watches[id]; ok && !w.unhealthySince.IsZero() {
		return w.unhealthySince
	}
	return fallback
}

func (s *Service) exitSeen(ctx context.Context, id string, finished time.Time) bool {
	var seen sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT exit_seen_at FROM servers WHERE id = ?`, id).Scan(&seen)
	return seen.Valid && seen.String >= finished.UTC().Format(time.RFC3339Nano)
}

func (s *Service) markExitSeen(ctx context.Context, id string, finished time.Time) {
	_, _ = s.DB.ExecContext(ctx, `UPDATE servers SET exit_seen_at = ? WHERE id = ?`, finished.UTC().Format(time.RFC3339Nano), id)
}

func (s *Service) everHealthy(ctx context.Context, id string, started time.Time) bool {
	var at sql.NullString
	_ = s.DB.QueryRowContext(ctx, `SELECT healthy_at FROM servers WHERE id = ?`, id).Scan(&at)
	if !at.Valid {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, at.String)
	return err == nil && t.After(started)
}

// stateOf is the server's state without the extras of a view (no RCON call).
func (s *Service) stateOf(ctx context.Context, sv Server) (string, error) {
	tr := s.transition(sv.ID)
	st, err := s.Engine.Inspect(ctx, containerName(sv.ID))
	if err != nil {
		return "", err
	}
	return DeriveState(st, s.hints(ctx, sv, st, tr)), nil
}

// hints gathers what DeriveState needs beyond the container state. The
// transition is read before st: an operation ending in between would
// otherwise leave neither, and a starting server would look stopped.
func (s *Service) hints(ctx context.Context, sv Server, st docker.State, transition string) StateHints {
	h := StateHints{LastError: sv.LastError, Transition: transition}
	if st.Running && st.Health == "unhealthy" {
		h.EverHealthy = s.everHealthy(ctx, sv.ID, st.StartedAt)
	}
	if st.Exists && !st.Running && !st.FinishedAt.IsZero() {
		h.ExitHandled = s.exitSeen(ctx, sv.ID, st.FinishedAt)
	}
	return h
}

// minecraftStarted: Minecraft opened logs/latest.log during this run of the
// container. The image prepares everything (downloads, mods, modpack) before
// starting Minecraft, so an exit without it is the image failing. Unknown
// cases count as started: they stay ordinary crashes.
func (s *Service) minecraftStarted(id string, startedAt time.Time) bool {
	if startedAt.IsZero() {
		return true
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return true
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat("logs/latest.log")
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return err != nil || !info.ModTime().Before(startedAt)
}
