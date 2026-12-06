package servers_test

import (
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/mcconfig"
	"warden/internal/servers"
)

const sampleLog = `[14:00:01] [Server thread/INFO]: Starting minecraft server version 26.3
[14:00:03] [Server thread/WARN]: Ambiguity between arguments
[14:00:10] [Server thread/INFO]: Done (8.123s)! For help, type "help"
[14:02:01] [Server thread/ERROR]: Encountered an unexpected exception
java.lang.IllegalStateException: Ticking entity
	at net.minecraft.world.level.Level.guardEntityTick(Level.java:812)
[14:02:05] [Server thread/WARN]: Can't keep up! Is the server overloaded?
[14:02:06] [Server thread/INFO]: Alex joined the game
[14:03:00] [Server thread/ERROR]: Could not save chunk
`

func logsDir(t *testing.T, e *env) string {
	t.Helper()
	dir := filepath.Join(e.dataDir, "servers", "survie", "data", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func gz(t *testing.T, path, content string, mod time.Time) {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(content))
	_ = w.Close()
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(path, mod, mod)
}

func TestListLogsNewestFirst(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	dir := logsDir(t, e)
	now := time.Now()
	gz(t, filepath.Join(dir, "2026-12-02-9.log.gz"), "a", now.Add(-3*time.Hour))
	gz(t, filepath.Join(dir, "2026-12-02-10.log.gz"), "b", now.Add(-2*time.Hour))
	_ = os.WriteFile(filepath.Join(dir, "latest.log"), []byte(sampleLog), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "debug.log"), []byte("x"), 0o644)
	_ = os.Symlink("/etc/passwd", filepath.Join(dir, "2026-12-01-1.log.gz"))
	files, err := e.svc.ListLogs(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "latest.log,2026-12-02-10.log.gz,2026-12-02-9.log.gz" {
		t.Fatalf("names = %v", names)
	}
}

func TestReadLogFilterAndSearch(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	_ = os.WriteFile(filepath.Join(logsDir(t, e), "latest.log"), []byte(sampleLog), 0o644)
	page, err := e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{})
	if err != nil || len(page.Entries) != 7 || page.HasMore {
		t.Fatalf("all: %d %v %v", len(page.Entries), page.HasMore, err)
	}
	if len(page.ErrorLines) != 2 || page.ErrorLines[0] != 4 || page.ErrorLines[1] != 9 {
		t.Fatalf("errorLines = %v", page.ErrorLines)
	}
	page, _ = e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{Levels: []string{"error"}})
	if len(page.Entries) != 2 || page.Entries[0].N != 4 {
		t.Fatalf("errors: %+v", page.Entries)
	}
	page, _ = e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{Search: "alex"})
	if len(page.Entries) != 1 || page.Entries[0].Text != "Alex joined the game" {
		t.Fatalf("search: %+v", page.Entries)
	}
	page, _ = e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{Levels: []string{"warn", "error"}, Search: "keep up"})
	if len(page.Entries) != 1 || page.Entries[0].Level != "WARN" {
		t.Fatalf("both: %+v", page.Entries)
	}
}

func TestReadLogPagination(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	_ = os.WriteFile(filepath.Join(logsDir(t, e), "latest.log"), []byte(sampleLog), 0o644)
	page, _ := e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{Limit: 3})
	if len(page.Entries) != 3 || !page.HasMore || page.Entries[0].N != 7 || page.Entries[2].N != 9 {
		t.Fatalf("last page: %+v more=%v", page.Entries, page.HasMore)
	}
	page, _ = e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{Limit: 3, Before: 7})
	if len(page.Entries) != 3 || !page.HasMore || page.Entries[0].N != 2 || page.Entries[2].N != 4 {
		t.Fatalf("previous page: %+v more=%v", page.Entries, page.HasMore)
	}
	page, _ = e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{Limit: 3, Before: 2})
	if len(page.Entries) != 1 || page.HasMore {
		t.Fatalf("first page: %+v more=%v", page.Entries, page.HasMore)
	}
}

func TestReadLogGz(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	gz(t, filepath.Join(logsDir(t, e), "2026-12-02-1.log.gz"), sampleLog, time.Now())
	page, err := e.svc.ReadLog(ctx(), "survie", "2026-12-02-1.log.gz", servers.LogQuery{})
	if err != nil || len(page.Entries) != 7 {
		t.Fatalf("%d %v", len(page.Entries), err)
	}
}

func TestReadLogRejectsTraversalAndSymlink(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	dir := logsDir(t, e)
	for _, name := range []string{"../warden.yaml", "../../../../warden.yaml", "/etc/passwd", "debug.log", "latest.log/../x"} {
		if _, err := e.svc.ReadLog(ctx(), "survie", name, servers.LogQuery{}); !errors.Is(err, servers.ErrLogNotFound) {
			t.Errorf("%q: err = %v", name, err)
		}
	}
	_ = os.Remove(filepath.Join(dir, "latest.log"))
	_ = os.Symlink("/etc/passwd", filepath.Join(dir, "latest.log"))
	if _, err := e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{}); !errors.Is(err, mcconfig.ErrNotRegular) {
		t.Fatalf("symlink: err = %v", err)
	}
	if _, err := e.svc.ReadLog(ctx(), "survie", "2026-12-02-1.log.gz", servers.LogQuery{}); !errors.Is(err, servers.ErrLogNotFound) {
		t.Fatalf("missing: err = %v", err)
	}
}

func TestReadLogBounds(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	dir := logsDir(t, e)
	_ = os.WriteFile(filepath.Join(dir, "2026-12-02-1.log.gz"), []byte("this is not gzip"), 0o644)
	if _, err := e.svc.ReadLog(ctx(), "survie", "2026-12-02-1.log.gz", servers.LogQuery{}); !errors.Is(err, servers.ErrLogUnreadable) {
		t.Fatalf("corrupt gz: %v", err)
	}
	restore := servers.SetMaxLogBytes(1 << 20)
	defer restore()
	_ = os.WriteFile(filepath.Join(dir, "latest.log"), bytes.Repeat([]byte("[14:00:01] [main/INFO]: line\n"), 50000), 0o644)
	if _, err := e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{}); !errors.Is(err, servers.ErrLogTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	gz(t, filepath.Join(dir, "2026-12-02-2.log.gz"), strings.Repeat("[14:00:01] [main/INFO]: line\n", 50000), time.Now())
	if _, err := e.svc.ReadLog(ctx(), "survie", "2026-12-02-2.log.gz", servers.LogQuery{}); !errors.Is(err, servers.ErrLogTooLarge) {
		t.Fatalf("gz bomb: %v", err)
	}
	restore()
	_ = os.WriteFile(filepath.Join(dir, "latest.log"), []byte("[14:00:01] [main/INFO]: "+strings.Repeat("x", 10<<20)+"\n"), 0o644)
	page, err := e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{})
	if err != nil || len(page.Entries) != 1 || len(page.Entries[0].Text) > 64<<10 {
		t.Fatalf("long line: %v", err)
	}
}

func TestReadLogHidesRCONChatter(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	log := "[13:46:00] [RCON Listener #1/INFO]: Thread RCON Client /0:0:0:0:0:0:0:1 started\n" +
		"[13:46:00] [RCON Client /0:0:0:0:0:0:0:1 #2/INFO]: Thread RCON Client /0:0:0:0:0:0:0:1 shutting down\n" +
		"[13:46:01] [Server thread/INFO]: Alex joined the game\n"
	_ = os.WriteFile(filepath.Join(logsDir(t, e), "latest.log"), []byte(log), 0o644)
	page, err := e.svc.ReadLog(ctx(), "survie", "latest.log", servers.LogQuery{})
	if err != nil || len(page.Entries) != 1 || page.Entries[0].Text != "Alex joined the game" {
		t.Fatalf("%+v %v", page.Entries, err)
	}
}
