package servers_test

import (
	"archive/tar"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/klauspost/compress/zstd"

	"warden/internal/servers"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRestoreRoundTrip(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	data := world(t, e, "survie")
	rcon(e, nil)
	bid, err := e.svc.Backup(ctx(), "survie", "manual", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(data, "world/level.dat"), []byte("griefed"), 0o644)
	_ = os.WriteFile(filepath.Join(data, "world/new-file"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(data, "logs/latest.log"), []byte("today's log"), 0o644)
	if err := e.svc.Restore(ctx(), "survie", bid); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if got := read(t, filepath.Join(data, "world/level.dat")); got != "level" {
		t.Fatalf("level.dat = %q", got)
	}
	if _, err := os.Stat(filepath.Join(data, "world/new-file")); !os.IsNotExist(err) {
		t.Fatal("file created after the backup survived")
	}
	if got := read(t, filepath.Join(data, "logs/latest.log")); got != "today's log" {
		t.Fatalf("logs touched: %q", got)
	}
	if e.events(t, "restore_done") != 1 {
		t.Fatal("no restore_done event")
	}
}

func TestRestoreMakesSafetyBackupFirst(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	data := world(t, e, "survie")
	rcon(e, nil)
	bid, _ := e.svc.Backup(ctx(), "survie", "manual", "")
	_ = os.WriteFile(filepath.Join(data, "world/level.dat"), []byte("griefed"), 0o644)
	_ = e.svc.Restore(ctx(), "survie", bid)
	e.svc.Wait()
	var sid int64
	if err := e.svc.DB.QueryRow(`SELECT id FROM backups WHERE kind = 'safety'`).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	if !archiveHasContent(t, e.backupFile(t, sid), "world/level.dat", "griefed") {
		t.Fatal("safety backup does not hold the state before restoring")
	}
}

func TestRestoreRestartsOnlyIfRunning(t *testing.T) {
	for _, wasRunning := range []bool{true, false} {
		e := newEnv(t)
		running(t, e)
		world(t, e, "survie")
		rcon(e, nil)
		bid, _ := e.svc.Backup(ctx(), "survie", "manual", "")
		if !wasRunning {
			_ = e.svc.Stop(ctx(), "survie")
			e.svc.Wait()
		}
		e.eng.Calls = nil
		_ = e.svc.Restore(ctx(), "survie", bid)
		e.svc.Wait()
		started := slices.Contains(e.eng.Calls, "start warden-survie")
		if started != wasRunning {
			t.Fatalf("wasRunning=%v started=%v calls=%v", wasRunning, started, e.eng.Calls)
		}
		if d := e.state(t, "survie").DesiredState; (d == "running") != wasRunning {
			t.Fatalf("desired = %s", d)
		}
	}
}

// hostile writes a tar.zst with one entry of each given header.
func hostile(t *testing.T, path string, hdrs ...*tar.Header) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	f, _ := os.Create(path)
	zw, _ := zstd.NewWriter(f)
	tw := tar.NewWriter(zw)
	for _, h := range hdrs {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = tw.Write(make([]byte, h.Size))
		}
	}
	_ = tw.Close()
	_ = zw.Close()
	_ = f.Close()
}

func TestRestoreRejectsHostileArchive(t *testing.T) {
	cases := map[string]*tar.Header{
		"parent":   {Name: "../evil", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644},
		"deep":     {Name: "world/../../evil", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644},
		"absolute": {Name: "/tmp/evil", Typeflag: tar.TypeReg, Size: 1, Mode: 0o644},
		"symlink":  {Name: "world/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		"hardlink": {Name: "world/hard", Typeflag: tar.TypeLink, Linkname: "/etc/passwd"},
		"fifo":     {Name: "world/fifo", Typeflag: tar.TypeFifo},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			running(t, e)
			data := world(t, e, "survie")
			rcon(e, nil)
			rel := "survie/survie-manual-20261203-140000.tar.zst"
			hostile(t, filepath.Join(e.dataDir, "backups", rel),
				&tar.Header{Name: "world/", Typeflag: tar.TypeDir, Mode: 0o755},
				&tar.Header{Name: "world/level.dat", Typeflag: tar.TypeReg, Size: 3, Mode: 0o644}, h)
			res, _ := e.svc.DB.Exec(`INSERT INTO backups(server_id, server_name, kind, file, size_bytes, created_at) VALUES ('survie', 'Survie', 'manual', ?, 1, '2026-12-03T14:00:00Z')`, rel)
			bid, _ := res.LastInsertId()
			e.eng.Calls = nil
			_ = e.svc.Restore(ctx(), "survie", bid)
			e.svc.Wait()
			var details string
			_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'restore_failed'`).Scan(&details)
			if !strings.Contains(details, "archive_invalid") {
				t.Fatalf("details = %q", details)
			}
			if got := read(t, filepath.Join(data, "world/level.dat")); got != "level" {
				t.Fatalf("data changed: %q", got)
			}
			if slices.Contains(e.eng.Calls, "stop warden-survie") {
				t.Fatal("server stopped for an archive refused upfront")
			}
			for _, p := range []string{filepath.Join(e.dataDir, "servers", "survie", "evil"), filepath.Join(e.dataDir, "evil"), "/tmp/evil"} {
				if _, err := os.Lstat(p); err == nil {
					t.Fatalf("%s written", p)
				}
			}
		})
	}
}

func TestRestoreDeletedArchiveRefused(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	res, _ := e.svc.DB.Exec(`INSERT INTO backups(server_id, server_name, kind, file, size_bytes, created_at) VALUES ('survie', 'Survie', 'deleted', 'survie/x.tar.zst', 1, '2026-12-03T14:00:00Z')`)
	bid, _ := res.LastInsertId()
	if err := e.svc.Restore(ctx(), "survie", bid); !errors.Is(err, servers.ErrBackupNotFound) {
		t.Fatalf("deleted: %v", err)
	}
	if err := e.svc.Restore(ctx(), "survie", 9999); !errors.Is(err, servers.ErrBackupNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestRestoreRefusedUpfrontWhenDiskFull(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	rcon(e, nil)
	bid, err := e.svc.Backup(ctx(), "survie", "manual", "")
	if err != nil {
		t.Fatal(err)
	}
	e.svc.DiskUsage = func(string) (uint64, uint64, error) { return 10, 1 << 40, nil }
	e.eng.Calls = nil
	if err := e.svc.Restore(ctx(), "survie", bid); !errors.Is(err, servers.ErrDiskFull) {
		t.Fatalf("err = %v, want ErrDiskFull", err)
	}
	e.svc.Wait()
	if len(e.eng.Calls) != 0 || !e.running("warden-survie") {
		t.Fatalf("server touched: %v", e.eng.Calls)
	}
}

// Space runs out between the click and the safety backup: the server that was
// running comes back, and the journal gets a reason it can translate.
func TestRestoreRelaunchesWhenSafetyBackupFails(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	rcon(e, nil)
	bid, err := e.svc.Backup(ctx(), "survie", "manual", "")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	e.svc.DiskUsage = func(string) (uint64, uint64, error) {
		if calls.Add(1) == 1 {
			return 1 << 40, 1 << 41, nil
		}
		return 10, 1 << 40, nil
	}
	if err := e.svc.Restore(ctx(), "survie", bid); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'restore_failed'`).Scan(&details)
	if !strings.Contains(details, `"reason":"disk_full"`) {
		t.Fatalf("details = %q", details)
	}
	if !e.running("warden-survie") {
		t.Fatal("server left stopped after a failed restore")
	}
}
