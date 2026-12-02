package audit_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"warden/internal/audit"
	"warden/internal/store"
)

func TestRecordStoresEvent(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	r := &audit.Recorder{DB: db, Now: func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) }}
	if err := r.Record(context.Background(), "salim", "server.start", "survie", map[string]any{"port": 25565}); err != nil {
		t.Fatal(err)
	}
	var at, actor, action, target, details string
	if err := db.QueryRow(`SELECT at, actor, action, target, details FROM audit_events`).Scan(&at, &actor, &action, &target, &details); err != nil {
		t.Fatal(err)
	}
	if at != "2026-12-02T10:00:00Z" || actor != "salim" || action != "server.start" || target != "survie" || details != `{"port":25565}` {
		t.Fatalf("row = %s %s %s %s %s", at, actor, action, target, details)
	}
}

func TestNilRecorderIsNoop(t *testing.T) {
	var r *audit.Recorder
	if err := r.Record(context.Background(), "a", "b", "c", nil); err != nil {
		t.Fatal(err)
	}
}
