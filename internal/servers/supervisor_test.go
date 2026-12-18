package servers_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"warden/internal/docker"
	"warden/internal/servers"
)

// supervised starts the supervisor with instant relaunch delays and a fast sweep.
func supervised(t *testing.T, e *env) *atomic.Int64 {
	t.Helper()
	clock := &atomic.Int64{}
	// Far ahead of the fake engine's real timestamps, so "seen by the supervisor" is recognizable.
	clock.Store(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	e.svc.Now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	e.svc.Delay = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Time{}
		return ch
	}
	e.svc.SweepEvery = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.svc.Supervise(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return clock
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *env) attempts(t *testing.T) int {
	t.Helper()
	var n int
	_ = e.svc.DB.QueryRow(`SELECT crash_attempts FROM servers WHERE id = 'survie'`).Scan(&n)
	return n
}

func (e *env) running(name string) bool {
	st, _ := e.eng.Inspect(context.Background(), name)
	return st.Running
}

func TestSuperviseRelaunchesAfterCrash(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Emit("warden-survie", "[14:02:01] [Server thread/ERROR]: Exception ticking world")
	e.eng.Exit("warden-survie", 1)
	waitFor(t, "relaunch", func() bool { return e.running("warden-survie") && e.attempts(t) == 1 })
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'crash'`).Scan(&details)
	if !strings.Contains(details, `"cause":"exited:1"`) || !strings.Contains(details, "Exception ticking world") || !strings.Contains(details, `"attempt":1`) {
		t.Fatalf("details = %s", details)
	}
	v := e.state(t, "survie")
	if v.LastCrash == nil || v.LastCrash.Cause != "exited:1" || v.CrashAttempts != 1 {
		t.Fatalf("view = %+v", v)
	}
}

func TestSuperviseOOMCause(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.OOM("warden-survie")
	waitFor(t, "relaunch", func() bool { return e.running("warden-survie") && e.attempts(t) == 1 })
	if v := e.state(t, "survie"); v.LastCrash == nil || v.LastCrash.Cause != "oom" {
		t.Fatalf("lastCrash = %+v", v.LastCrash)
	}
}

func TestSuperviseGivesUpAfterThree(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	for i := 1; i <= 3; i++ {
		e.eng.Exit("warden-survie", 1)
		waitFor(t, "relaunch", func() bool { return e.running("warden-survie") && e.attempts(t) == i })
	}
	e.eng.Exit("warden-survie", 1)
	waitFor(t, "give up", func() bool { return e.events(t, "gave_up") == 1 })
	time.Sleep(50 * time.Millisecond)
	if v := e.state(t, "survie"); v.State != servers.StateCrashed || e.running("warden-survie") {
		t.Fatalf("state = %s running=%v", v.State, e.running("warden-survie"))
	}
	if n := e.events(t, "gave_up"); n != 1 {
		t.Fatalf("gave_up events = %d", n)
	}
}

func TestSuperviseIgnoresRequestedStop(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	time.Sleep(60 * time.Millisecond)
	if e.events(t, "crash") != 0 || e.running("warden-survie") {
		t.Fatalf("crash events = %d", e.events(t, "crash"))
	}
	if v := e.state(t, "survie"); v.State != servers.StateStopped {
		t.Fatalf("state = %s", v.State)
	}
}

func TestSuperviseCleanExitStopsServer(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Exit("warden-survie", 0) // /stop typed in game
	waitFor(t, "stopped_ingame", func() bool { return e.events(t, "stopped_ingame") == 1 })
	if v := e.state(t, "survie"); v.DesiredState != "stopped" || e.running("warden-survie") {
		t.Fatalf("desired = %s", v.DesiredState)
	}
}

// Minecraft also exits with 0 when its settings stop it from starting
// (enable-code-of-conduct without its folder, TLS without a keystore).
func TestSuperviseFailedStartIsACrash(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Emit("warden-survie", "[12:11:26] [ServerMain/ERROR]: Failed to start the minecraft server")
	e.eng.Emit("warden-survie", "java.lang.IllegalArgumentException: Code of Conduct folder does not exist: codeofconduct")
	e.eng.Exit("warden-survie", 0)
	waitFor(t, "relaunch", func() bool { return e.attempts(t) == 1 })
	if n := e.events(t, "stopped_ingame"); n != 0 {
		t.Fatal("reported as stopped in game")
	}
}

func TestSuperviseFrozenServerRestarted(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	clock := supervised(t, e)
	waitFor(t, "healthy seen", func() bool {
		var at string
		_ = e.svc.DB.QueryRow(`SELECT COALESCE(healthy_at, '') FROM servers WHERE id = 'survie'`).Scan(&at)
		return at != ""
	})
	e.eng.SetHealth("warden-survie", "unhealthy")
	// Since moves from the container start to the supervisor's clock once it has seen the server unhealthy.
	waitFor(t, "unresponsive", func() bool {
		v := e.state(t, "survie")
		return v.State == servers.StateUnresponsive && v.Since.Year() == 2030
	})
	first, _ := e.eng.Inspect(context.Background(), "warden-survie")
	clock.Add(int64(5*time.Minute + time.Second))
	waitFor(t, "freeze relaunch", func() bool {
		st, _ := e.eng.Inspect(context.Background(), "warden-survie")
		return e.attempts(t) == 1 && st.Running && st.StartedAt.After(first.StartedAt)
	})
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'crash'`).Scan(&details)
	if !strings.Contains(details, `"cause":"unhealthy"`) {
		t.Fatalf("details = %s", details)
	}
}

func TestSuperviseIgnoresUnmanagedContainer(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	_ = e.eng.Create(context.Background(), dockerSpec("other-db"))
	_ = e.eng.Start(context.Background(), "other-db")
	e.eng.Calls = nil
	e.eng.Exit("other-db", 1)
	time.Sleep(60 * time.Millisecond)
	for _, c := range e.eng.Calls {
		if strings.Contains(c, "other-db") {
			t.Fatalf("touched: %v", e.eng.Calls)
		}
	}
}

func TestCrashSeen(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Exit("warden-survie", 1)
	waitFor(t, "crash", func() bool { return e.state(t, "survie").LastCrash != nil })
	if err := e.svc.CrashSeen(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	if v := e.state(t, "survie"); v.LastCrash != nil {
		t.Fatalf("lastCrash = %+v", v.LastCrash)
	}
}

func dockerSpec(name string) docker.ContainerSpec { return docker.ContainerSpec{Name: name} }

func TestImageFailureIsNotRelaunched(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Emit("warden-survie", "\x1b[1;31m[mc-image-helper] 10:05:23.345 ERROR : Invalid parameter provided for 'modrinth' command: "+
		"No files are available for the project 'Phosphor' for loader fabric and Minecraft version 26.3")
	e.eng.Exit("warden-survie", 2)
	waitFor(t, "image failure", func() bool { return e.state(t, "survie").ImageFailure != nil })
	time.Sleep(50 * time.Millisecond) // several sweeps: still no relaunch
	v := e.state(t, "survie")
	if e.running("warden-survie") || e.attempts(t) != 0 {
		t.Fatalf("relaunched: attempts=%d", e.attempts(t))
	}
	if v.Crash != "image:no_compatible_version" || v.ImageFailure == nil || v.ImageFailure.Subject != "Phosphor" {
		t.Fatalf("crash=%q image=%+v", v.Crash, v.ImageFailure)
	}
	if v.LastCrash == nil || v.LastCrash.Cause != "image:no_compatible_version" {
		t.Fatalf("lastCrash = %+v", v.LastCrash)
	}
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'image_failed'`).Scan(&n)
	var crashes int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = 'crash'`).Scan(&crashes)
	if n != 1 || crashes != 0 {
		t.Fatalf("image_failed=%d crash=%d", n, crashes)
	}
	var desired string
	_ = e.svc.DB.QueryRow(`SELECT desired_state FROM servers WHERE id = 'survie'`).Scan(&desired)
	if desired != "running" {
		t.Fatalf("desired = %q", desired)
	}
	// A new start clears it.
	if err := e.svc.Start(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	// The page shows no crash notice for an image failure once it is fixed,
	// so the card's badge must go too: nothing would let the admin dismiss it.
	if v := e.state(t, "survie"); v.ImageFailure != nil || v.Crash != "" || v.LastCrash != nil {
		t.Fatalf("after start: crash=%q image=%+v lastCrash=%+v", v.Crash, v.ImageFailure, v.LastCrash)
	}
}

// An exit before Minecraft opened its log is the image failing to prepare the
// server, whatever the image printed: not relaunched.
func TestExitBeforeMinecraftIsAnImageFailure(t *testing.T) {
	for name, prepare := range map[string]func(log string) error{
		"no log":    os.Remove,
		"stale log": func(log string) error { old := time.Now().Add(-time.Hour); return os.Chtimes(log, old, old) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			running(t, e)
			supervised(t, e)
			if err := prepare(filepath.Join(e.dataDir, "servers", "survie", "data", "logs", "latest.log")); err != nil {
				t.Fatal(err)
			}
			e.eng.Exit("warden-survie", 1)
			// The state is already "crashed" before the supervisor has looked at the exit.
			waitFor(t, "image failure", func() bool { return e.state(t, "survie").ImageFailure != nil })
			time.Sleep(50 * time.Millisecond) // long enough for a wrong relaunch
			v := e.state(t, "survie")
			if e.running("warden-survie") || e.attempts(t) != 0 || v.Crash != "image:setup_failed" || v.ImageFailure == nil {
				t.Fatalf("attempts=%d crash=%q image=%+v", e.attempts(t), v.Crash, v.ImageFailure)
			}
		})
	}
}

// Once Minecraft has written its log, an exit is a crash: relaunched.
func TestExitAfterMinecraftStartedIsACrash(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Exit("warden-survie", 1)
	waitFor(t, "relaunch", func() bool { return e.attempts(t) == 1 })
	if v := e.state(t, "survie"); v.ImageFailure != nil {
		t.Fatalf("image = %+v", v.ImageFailure)
	}
}

// The image message of an earlier run does not make a later crash an image failure.
func TestOldImageMessageDoesNotClassifyALaterCrash(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Emit("warden-survie", "[mc-image-helper] ERROR : No files are available for the project 'Phosphor' for loader fabric and Minecraft version 26.3")
	e.eng.Exit("warden-survie", 2)
	waitFor(t, "image failure", func() bool { return e.state(t, "survie").ImageFailure != nil })
	if err := e.svc.Start(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	time.Sleep(5 * time.Millisecond)
	e.eng.Exit("warden-survie", 1)
	waitFor(t, "relaunch", func() bool { return e.attempts(t) == 1 })
	if v := e.state(t, "survie"); v.ImageFailure != nil {
		t.Fatalf("image = %+v", v.ImageFailure)
	}
}

// The files to download by hand reach the server view.
func TestManualDownloadFilesReachTheView(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	supervised(t, e)
	e.eng.Emit("warden-survie", "[mc-image-helper] WARN  : The authors of the mod 'Display Case' have disallowed project distribution. "+
		"Manually download the file 'Display Case 1.0.6' from https://www.curseforge.com/minecraft/mc-mods/display-case and supply via downloads repo or separately.")
	_ = os.Remove(filepath.Join(e.dataDir, "servers", "survie", "data", "logs", "latest.log"))
	e.eng.Exit("warden-survie", 1)
	waitFor(t, "image failure", func() bool { return e.state(t, "survie").ImageFailure != nil })
	f := e.state(t, "survie").ImageFailure
	if f.Code != "manual_download_needed" || len(f.Files) != 1 || f.Files[0].URL != "https://www.curseforge.com/minecraft/mc-mods/display-case" {
		t.Fatalf("image = %+v", f)
	}
}

func TestSuperviseStopsAServerHungAfterACrashReport(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait() // running, never healthy: "starting"
	first, _ := e.eng.Inspect(context.Background(), "warden-survie")
	supervised(t, e)
	dir := filepath.Join(e.dataDir, "servers", "survie", "data", "crash-reports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(dir, "crash-2030-01-01_00.00.00-server.txt")
	// Dated now (real time): after the first start, before the relaunch, as in
	// real life; the supervisor's clock (2030) makes it old enough at once. Set
	// explicitly: the kernel's file times are coarser than the engine's StartedAt.
	_ = os.WriteFile(report, []byte("---- Minecraft Crash Report ----"), 0o644)
	now := time.Now()
	_ = os.Chtimes(report, now, now)
	waitFor(t, "hung server relaunched", func() bool {
		st, _ := e.eng.Inspect(context.Background(), "warden-survie")
		return e.attempts(t) == 1 && st.Running && st.StartedAt.After(first.StartedAt)
	})
	time.Sleep(100 * time.Millisecond)
	if n := e.attempts(t); n != 1 {
		t.Fatalf("the report of the first run stopped the relaunched server again: %d attempts", n)
	}
	var details string
	_ = e.svc.DB.QueryRow(`SELECT details FROM events WHERE kind = 'crash'`).Scan(&details)
	if !strings.Contains(details, `"cause":"crash_report"`) || !strings.Contains(details, report[len(e.dataDir+"/servers/survie/data/"):]) {
		t.Fatalf("details = %s", details)
	}
}
