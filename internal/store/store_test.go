package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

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
	if v != 11 {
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
	if v, _ := goose.GetDBVersion(db); v != 11 {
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

func TestPurgeKeepsRecent(t *testing.T) {
	db, _ := open(t)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for _, days := range []int{31, 29} {
		at := now.AddDate(0, 0, -days).Format(time.RFC3339Nano)
		if _, err := db.Exec(`INSERT INTO audit_events(at, action, target) VALUES (?, 'server.start', 's')`, at); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO events(at, server_id, kind) VALUES (?, 's', 'crash')`, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Purge(context.Background(), db, now.AddDate(0, 0, -30)); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"audit_events", "events"} {
		var n int
		var at string
		if err := db.QueryRow(`SELECT COUNT(*), MAX(at) FROM `+table).Scan(&n, &at); err != nil {
			t.Fatal(err)
		}
		if n != 1 || at != now.AddDate(0, 0, -29).Format(time.RFC3339Nano) {
			t.Fatalf("%s: n=%d at=%s", table, n, at)
		}
	}
}

// TestMigration00007UpDown: the J4 schema applies over a J3 database without
// losing its backups, and accepts the new 'upgrade' backup kind only.
func TestMigration00007UpDown(t *testing.T) {
	db, _ := open(t)
	ctx := context.Background()
	p, err := goose.NewProvider(goose.DialectSQLite3, db, os.DirFS("migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO backups(server_id, server_name, kind, file, size_bytes, created_at)
		VALUES ('survie', 'Survie', 'manual', 'survie/a.tar.zst', 10, '2026-12-03T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM backups WHERE file = 'survie/a.tar.zst' AND kind = 'manual'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("J3 backup kept: n=%d err=%v", n, err)
	}
	if _, err := db.Exec(`INSERT INTO backups(server_id, server_name, kind, file, size_bytes, created_at)
		VALUES ('survie', 'Survie', 'upgrade', 'survie/b.tar.zst', 10, '2026-12-04T10:00:00Z')`); err != nil {
		t.Fatalf("upgrade kind refused: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO backups(server_id, server_name, kind, file, size_bytes, created_at)
		VALUES ('survie', 'Survie', 'foo', 'survie/c.tar.zst', 10, '2026-12-04T10:00:00Z')`); err == nil {
		t.Fatal("unknown kind accepted")
	}
	for _, q := range []string{
		`SELECT id, server_id, source, ref, label, page_url, fixed, enabled, added_at FROM mod_entries`,
		`SELECT id, server_id, at, from_version, to_version, from_label, to_label, from_image, from_pack, mods_before, backup_id, rolled_back_at FROM version_changes`,
		`SELECT pack, last_start_at, mod_sources, mod_count FROM servers`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := p.DownTo(ctx, 6); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM backups WHERE kind = 'manual'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("down keeps J3 backups: n=%d err=%v", n, err)
	}
}

func TestMigration00008UpDown(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`INSERT INTO notify_cursors(destination_id, last_event_id, updated_at) VALUES ('amis', 3, 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(db, "migrations", 7); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`SELECT 1 FROM notify_cursors`); err == nil {
		t.Fatal("notify_cursors still there after down")
	}
}

func TestMigration00009UpAndDown(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`INSERT INTO mod_entries(server_id, source, ref, added_at, kind, version_id) VALUES ('s', 'modrinth', 'sodium:abc', 'x', 'dependency', 'abc')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO mod_requires(dependency_id, entry_id) VALUES (1, 2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO mod_entries(server_id, source, ref, added_at, kind) VALUES ('s', 'modrinth', 'x', 'x', 'other')`); err == nil {
		t.Fatal("kind must be entry or dependency")
	}
	if err := goose.DownTo(db, "migrations", 8); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`SELECT 1 FROM mod_requires`, `SELECT 1 FROM jar_ids`, `SELECT kind FROM mod_entries`, `SELECT mods_pinned FROM servers`, `SELECT pack_new_version FROM servers`, `SELECT kind FROM version_changes`} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("%q still works after down", q)
		}
	}
	var ref string
	if err := db.QueryRow(`SELECT ref FROM mod_entries`).Scan(&ref); err != nil || ref != "sodium:abc" {
		t.Fatalf("row lost on down: %q %v", ref, err)
	}
}

func TestMigration00010UpAndDown(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`INSERT INTO pack_files(server_id, position, project_id, file_id) VALUES ('s', 0, 'p', 'f')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`SELECT pack_files_key FROM servers`); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(db, "migrations", 9); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`SELECT 1 FROM pack_files`, `SELECT pack_files_key FROM servers`, `SELECT pack_sync FROM servers`} {
		if _, err := db.Exec(q); err == nil {
			t.Fatalf("%q still works after down", q)
		}
	}
}

// TestMigration00011PackLoader: a CurseForge pack recorded without its loader
// has its cached content forgotten, so the next read records the loader.
func TestMigration00011PackLoader(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := goose.DownTo(db, "migrations", 10); err != nil {
		t.Fatal(err)
	}
	for i, pack := range []string{`{"source":"curseforge","loader":""}`, `{"source":"curseforge","loader":"forge"}`, `{"source":"modrinth","loader":""}`} {
		if _, err := db.Exec(`INSERT INTO servers(id, name, type, mc_version, port, memory_mb, rcon_password, created_at, pack, pack_files_key)
			VALUES (?, ?, 'modpack', '1.20.1', ?, 4096, 'x', '2026-12-18', ?, 'k')`, fmt.Sprint(i), fmt.Sprint(i), 25565+i, pack); err != nil {
			t.Fatal(err)
		}
	}
	if err := goose.Up(db, "migrations"); err != nil {
		t.Fatal(err)
	}
	var keys []string
	rows, err := db.Query(`SELECT pack_files_key FROM servers ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		keys = append(keys, k)
	}
	if fmt.Sprint(keys) != "[ k k]" {
		t.Fatalf("keys = %q, want only the CurseForge pack without loader forgotten", keys)
	}
}
