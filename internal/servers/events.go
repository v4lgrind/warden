package servers

import (
	"strings"
	"warden/internal/imagelog"

	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Server event kinds, shown in the journal.
const (
	EventCrash           = "crash"
	EventGaveUp          = "gave_up"
	EventImageFailed     = "image_failed" // the image could not get a mod: not relaunched
	EventSlowStart       = "slow_start"
	EventStoppedInGame   = "stopped_ingame"
	EventAutostart       = "autostart"
	EventLogError        = "log_error"
	EventLogStartupError = "log_startup_error"
	EventLag             = "lag"
	EventCrashReport     = "crash_report"
	EventBackupDone      = "backup_done"
	EventBackupFailed    = "backup_failed"
	EventRestoreDone     = "restore_done"
	EventRestoreFailed   = "restore_failed"
	EventSaveOnFailed    = "save_on_failed"
	EventNotifyFailed    = "notify_failed" // written by package notify: a destination gave up
	EventTaskDone        = "task_done"
	EventTaskFailed      = "task_failed"
	EventTaskSkipped     = "task_skipped" // the server was not online at the slot
)

// event records something that happened to a server (not an admin action:
// those go to the audit). It returns the event id, or 0 if it could not be stored.
func (s *Service) event(ctx context.Context, serverID, kind string, details map[string]any) int64 {
	var d any
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "event %s %s: %v\n", serverID, kind, err)
			return 0
		}
		d = string(b)
	}
	res, err := s.DB.ExecContext(context.WithoutCancel(ctx),
		`INSERT INTO events(at, server_id, kind, details) VALUES (?, ?, ?, ?)`,
		s.now().UTC().Format(time.RFC3339Nano), serverID, kind, d)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "event %s %s: %v\n", serverID, kind, err)
		return 0
	}
	id, _ := res.LastInsertId()
	return id
}

// lastCrash returns the crash the admin has not acknowledged yet.
func (s *Service) lastCrash(ctx context.Context, id string) *CrashNotice {
	var n CrashNotice
	var at string
	var details sql.NullString
	// An image failure stops counting once the server is no longer on it: the
	// page then shows no notice for it, so nothing could dismiss it.
	err := s.DB.QueryRowContext(ctx, `SELECT e.id, e.at, e.details FROM servers s JOIN events e ON e.id = s.crash_unseen_event
		WHERE s.id = ? AND (e.kind != ? OR IFNULL(s.last_error, '') LIKE 'image:%')`, id, EventImageFailed).
		Scan(&n.EventID, &at, &details)
	if err != nil {
		return nil
	}
	n.At, _ = time.Parse(time.RFC3339Nano, at)
	var d struct {
		Cause string `json:"cause"`
	}
	_ = json.Unmarshal([]byte(details.String), &d)
	n.Cause = d.Cause
	return &n
}

// imageFailure returns the download failure the server stopped on, while
// it is still its last error.
func (s *Service) imageFailure(ctx context.Context, sv Server) *imagelog.Failure {
	if !strings.HasPrefix(sv.LastError, "image:") {
		return nil
	}
	var details string
	if err := s.DB.QueryRowContext(ctx, `SELECT details FROM events WHERE server_id = ? AND kind = ? ORDER BY id DESC LIMIT 1`,
		sv.ID, EventImageFailed).Scan(&details); err != nil {
		return nil
	}
	var f imagelog.Failure
	if json.Unmarshal([]byte(details), &f) != nil || f.Code == "" {
		return nil
	}
	return &f
}
