// Package audit records what was done through Warden: who, what, on which target.
package audit

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Recorder writes audit events. A nil Recorder records nothing.
type Recorder struct {
	DB  *sql.DB
	Now func() time.Time
}

// Record stores one event. details may be nil.
func (r *Recorder) Record(ctx context.Context, actor, action, target string, details map[string]any) error {
	if r == nil || r.DB == nil {
		return nil
	}
	now := time.Now()
	if r.Now != nil {
		now = r.Now()
	}
	var d any
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return err
		}
		d = string(b)
	}
	_, err := r.DB.ExecContext(ctx,
		`INSERT INTO audit_events(at, actor, action, target, details) VALUES (?, ?, ?, ?, ?)`,
		now.UTC().Format(time.RFC3339Nano), actor, action, target, d)
	return err
}
