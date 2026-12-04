package servers_test

import (
	"time"

	"slices"
	"testing"
)

// running creates the "survie" server and leaves it running and healthy.
func running(t *testing.T, e *env) {
	t.Helper()
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
}

func (e *env) events(t *testing.T, kind string) int {
	t.Helper()
	var n int
	if err := e.svc.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE kind = ?`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) reconcile(t *testing.T) {
	t.Helper()
	e.eng.Calls = nil
	if err := e.svc.Reconcile(ctx()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
}

func (e *env) started() bool { return slices.Contains(e.eng.Calls, "start warden-survie") }

func TestReconcileStartsWantedAutostart(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	e.eng.Exit("warden-survie", 143) // machine shut down
	e.reconcile(t)
	if !e.started() || e.events(t, "autostart") != 1 {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
}

func TestReconcileSkipsAutostartOff(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	off := false
	if _, err := e.svc.UpdateSettings(ctx(), "survie", autostartInput(&off)); err != nil {
		t.Fatal(err)
	}
	e.eng.Exit("warden-survie", 143)
	e.reconcile(t)
	if e.started() {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
}

func TestReconcileSkipsWantedStopped(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	e.reconcile(t)
	if e.started() {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
}

func TestReconcileRecreatesMissingContainer(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	_ = e.eng.Remove(ctx(), "warden-survie")
	e.reconcile(t)
	if !slices.Contains(e.eng.Calls, "create warden-survie") || !e.started() {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
}

func TestReconcileSkipsExhausted(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	e.eng.Exit("warden-survie", 1)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET crash_attempts = 3, exit_seen_at = '9999' WHERE id = 'survie'`)
	e.reconcile(t)
	if e.started() {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
}

func TestReconcileLegacyDesiredFromContainer(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	in := valid()
	in.Name, in.Port = "Créatif", 25566
	_, _ = e.svc.Create(ctx(), in)
	e.svc.Wait()
	_ = e.eng.Stop(ctx(), "warden-creatif", 0)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET desired_state = NULL`)
	e.reconcile(t)
	if len(e.eng.Calls) != 0 {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
	if d := e.state(t, "survie").DesiredState; d != "running" {
		t.Fatalf("survie desired = %q", d)
	}
	if d := e.state(t, "creatif").DesiredState; d != "stopped" {
		t.Fatalf("creatif desired = %q", d)
	}
}

func TestReconcileRebootIsNotACrash(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	e.eng.Exit("warden-survie", 137) // killed after Docker's stop timeout
	e.reconcile(t)
	v := e.state(t, "survie")
	if e.events(t, "crash") != 0 || v.LastCrash != nil || !e.started() {
		t.Fatalf("crash events=%d lastCrash=%v calls=%v", e.events(t, "crash"), v.LastCrash, e.eng.Calls)
	}
}

func TestReconcileOOMWhileAwayRecordedOnce(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	off := false
	_, _ = e.svc.UpdateSettings(ctx(), "survie", autostartInput(&off))
	e.eng.OOM("warden-survie")
	e.reconcile(t)
	e.reconcile(t)
	if n := e.events(t, "crash"); n != 1 {
		t.Fatalf("crash events = %d", n)
	}
	if v := e.state(t, "survie"); v.LastCrash == nil || v.LastCrash.Cause != "oom" {
		t.Fatalf("lastCrash = %+v", v.LastCrash)
	}
}

// Upgrading from J2: servers a reboot killed under J2 (exit 137, no desired
// state yet) are neither crashes nor relaunched once the supervisor runs.
func TestReconcileLegacyExitIsNotACrash(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	e.eng.Exit("warden-survie", 137)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET desired_state = NULL`)
	e.reconcile(t)
	e.eng.Calls = nil
	supervised(t, e)
	time.Sleep(100 * time.Millisecond) // several sweeps
	if n := e.events(t, "crash"); n != 0 || e.attempts(t) != 0 || len(e.eng.Calls) != 0 {
		t.Fatalf("crash events=%d attempts=%d calls=%v", n, e.attempts(t), e.eng.Calls)
	}
	if d := e.state(t, "survie").DesiredState; d != "stopped" {
		t.Fatalf("desired = %q", d)
	}
}

// A server stopped on an image failure stays stopped across a reboot: the
// same mod would fail the same way.
func TestReconcileSkipsImageFailure(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	e.eng.Exit("warden-survie", 2)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET last_error = 'image:no_compatible_version', exit_seen_at = '9999' WHERE id = 'survie'`)
	e.reconcile(t)
	if e.started() || e.events(t, "autostart") != 0 {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
}
