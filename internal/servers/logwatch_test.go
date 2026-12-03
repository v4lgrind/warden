package servers_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (e *env) logAlert(t *testing.T) bool {
	t.Helper()
	return e.state(t, "survie").LogAlert
}

func TestLogWatchSetsBadge(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	waitFor(t, "healthy seen", func() bool {
		var at string
		_ = e.svc.DB.QueryRow(`SELECT COALESCE(healthy_at, '') FROM servers WHERE id = 'survie'`).Scan(&at)
		return at != ""
	})
	time.Sleep(30 * time.Millisecond) // let the watcher attach
	for _, l := range []string{
		"[14:02:01] [Server thread/ERROR]: Encountered an unexpected exception",
		"java.lang.IllegalStateException: Ticking entity",
		"\tat net.minecraft.world.level.Level.guardEntityTick(Level.java:812)",
		"[14:02:02] [Server thread/INFO]: Alex joined the game",
	} {
		e.eng.Emit("warden-survie", "\x1b[0m"+l)
	}
	waitFor(t, "badge", func() bool { return e.logAlert(t) })
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'log_error'`).Scan(&details)
	if !strings.Contains(details, "IllegalStateException") {
		t.Fatalf("details = %s", details)
	}
}

func TestLogWatchFlushesLastEntry(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.svc.LogFlushAfter = 20 * time.Millisecond
	waitFor(t, "healthy seen", func() bool {
		var at string
		_ = e.svc.DB.QueryRow(`SELECT COALESCE(healthy_at, '') FROM servers WHERE id = 'survie'`).Scan(&at)
		return at != ""
	})
	time.Sleep(30 * time.Millisecond)
	e.eng.Emit("warden-survie", "[14:02:01] [Server thread/ERROR]: Could not save chunk")
	waitFor(t, "badge from a trailing entry", func() bool { return e.logAlert(t) })
}

func TestCrashReportDetected(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	dir := filepath.Join(e.dataDir, "servers", "survie", "data", "crash-reports")
	_ = os.MkdirAll(dir, 0o755)
	old := filepath.Join(dir, "crash-2020-01-01_00.00.00-server.txt")
	_ = os.WriteFile(old, []byte("old"), 0o644)
	_ = os.Chtimes(old, time.Now().Add(-48*time.Hour), time.Now().Add(-48*time.Hour))
	supervised(t, e)
	time.Sleep(50 * time.Millisecond)
	if e.events(t, "crash_report") != 0 {
		t.Fatal("old report reported")
	}
	_ = os.WriteFile(filepath.Join(dir, "crash-2026-12-03_14.02.03-server.txt"), []byte("---- Minecraft Crash Report ----"), 0o644)
	waitFor(t, "crash report", func() bool { return e.events(t, "crash_report") == 1 && e.logAlert(t) })
	time.Sleep(50 * time.Millisecond)
	if n := e.events(t, "crash_report"); n != 1 {
		t.Fatalf("reported %d times", n)
	}
}

func TestLogsSeenClearsBadge(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET logs_alert_at = '2026-12-03T14:00:00Z' WHERE id = 'survie'`)
	if !e.logAlert(t) {
		t.Fatal("no badge")
	}
	if err := e.svc.LogsSeen(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	if e.logAlert(t) {
		t.Fatal("badge still there")
	}
}
