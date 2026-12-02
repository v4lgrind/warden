package store_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"warden/internal/store"
)

func open(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "warden.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func pragma(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	var v string
	if err := db.QueryRow("PRAGMA " + name).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpenEnablesWAL(t *testing.T) {
	db, _ := open(t)
	if v := pragma(t, db, "journal_mode"); v != "wal" {
		t.Errorf("journal_mode = %s", v)
	}
	if v := pragma(t, db, "foreign_keys"); v != "1" {
		t.Errorf("foreign_keys = %s", v)
	}
	if v := pragma(t, db, "busy_timeout"); v != "5000" {
		t.Errorf("busy_timeout = %s", v)
	}
}

func TestOpenAppliesMigrations(t *testing.T) {
	db, _ := open(t)
	v, err := goose.GetDBVersion(db)
	if err != nil {
		t.Fatal(err)
	}
	if v != 3 {
		t.Fatalf("version = %d", v)
	}
	if _, err := db.Exec(`INSERT INTO audit_events(at, action, target) VALUES ('2026-12-02T10:00:00Z', 'server.start', 'survie')`); err != nil {
		t.Fatal(err)
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	_, path := open(t)
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if v, _ := goose.GetDBVersion(db); v != 3 {
		t.Fatalf("version = %d", v)
	}
}

func TestDatabaseFileMode(t *testing.T) {
	_, path := open(t)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %o", st.Mode().Perm())
	}
}
