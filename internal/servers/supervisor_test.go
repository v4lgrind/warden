package servers_test

import (
	"context"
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
