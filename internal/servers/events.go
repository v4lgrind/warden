package servers

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Server event kinds, shown in the journal.
const (
	EventCrash           = "crash"
	EventGaveUp          = "gave_up"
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
