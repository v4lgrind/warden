package servers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// MaxCrashAttempts is how many automatic restarts Warden tries before giving up.
const MaxCrashAttempts = 3

// Reconcile brings servers back to what the admin wanted after Warden starts:
// a reboot of the machine or of Docker stopped them. It only looks at servers
// Warden created (the servers table), never at other containers.
func (s *Service) Reconcile(ctx context.Context) error {
	rows, err := s.DB.QueryContext(ctx, selectServer+` ORDER BY name`)
	if err != nil {
		return err
	}
	var all []Server
	for rows.Next() {
		sv, err := scanServer(rows)
		if err != nil {
			_ = rows.Close()
			return err
		}
		all = append(all, sv)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, sv := range all {
		if err := s.reconcileOne(ctx, sv); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "reconcile %s: %v\n", sv.ID, err)
		}
	}
	return nil
}

func (s *Service) reconcileOne(ctx context.Context, sv Server) error {
	st, err := s.Engine.Inspect(ctx, containerName(sv.ID))
	if err != nil {
		return err
	}
	if sv.DesiredState == "" {
		// Server from before J3: what it does now is what was wanted.
		desired := "stopped"
		if st.Running {
			desired = "running"
		}
		// An exit from before the upgrade (a J2 reboot) is history, not a crash:
		// mark it seen so the supervisor leaves it alone.
		var seen any
		if st.Exists && !st.Running && !st.FinishedAt.IsZero() {
			seen = st.FinishedAt.UTC().Format(time.RFC3339Nano)
		}
		_, err := s.DB.ExecContext(ctx, `UPDATE servers SET desired_state = ?, exit_seen_at = COALESCE(?, exit_seen_at) WHERE id = ?`, desired, seen, sv.ID)
		return err
	}
	if st.Exists && !st.Running && !st.FinishedAt.IsZero() {
		if err := s.exitWhileAway(ctx, sv.ID, st.FinishedAt, st.OOMKilled); err != nil {
			return err
		}
	}
	// An image failure is not relaunched by a reboot either: nothing changed.
	if sv.DesiredState == "running" && sv.Autostart && !st.Running && sv.CrashAttempts < MaxCrashAttempts &&
		!strings.HasPrefix(sv.LastError, "image:") {
		if err := s.launch(ctx, sv.ID); err != nil {
			return err
		}
		s.event(ctx, sv.ID, EventAutostart, nil)
	}
	return nil
}

// exitWhileAway handles a container exit that happened while Warden was not
// running. A reboot kills containers (exit 137 after Docker's stop timeout):
// that is not a crash. Running out of memory is, and is reported once.
func (s *Service) exitWhileAway(ctx context.Context, id string, finished time.Time, oom bool) error {
	var seen sql.NullString
	if err := s.DB.QueryRowContext(ctx, `SELECT exit_seen_at FROM servers WHERE id = ?`, id).Scan(&seen); err != nil {
		return err
	}
	at := finished.UTC().Format(time.RFC3339Nano)
	if seen.Valid && seen.String >= at {
		return nil
	}
	if oom {
		ev := s.event(ctx, id, EventCrash, map[string]any{"cause": "oom", "attempt": 0, "whileAway": true})
		if ev != 0 {
			if _, err := s.DB.ExecContext(ctx, `UPDATE servers SET crash_unseen_event = ? WHERE id = ?`, ev, id); err != nil {
				return err
			}
		}
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET exit_seen_at = ? WHERE id = ?`, at, id)
	return err
}

// launch starts a server in the background without touching what the admin
// asked for: no audit, desired state and crash count unchanged.
func (s *Service) launch(ctx context.Context, id string) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	image, rcon, err := s.imageAndRcon(ctx, sv)
	if err != nil {
		return err
	}
	s.setLastError(ctx, id, "")
	s.runJob(id, StateStarting, func(bg context.Context) { s.provisionAndStart(bg, sv, image, rcon) })
	return nil
}
