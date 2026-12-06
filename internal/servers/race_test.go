package servers_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"warden/internal/docker"
	"warden/internal/servers"
)

func TestDeleteDuringPullLeavesNoContainer(t *testing.T) {
	e := newEnv(t)
	gate := make(chan struct{})
	e.eng.PullGate = gate
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.svc.Delete(ctx(), "survie", "Survie") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		close(gate)
		t.Fatal("Delete blocked behind the image pull instead of cancelling it")
	}
	close(gate)
	e.svc.Wait()
	if _, ok := e.eng.Container("warden-survie"); ok {
		t.Fatal("a container was created after the server was deleted")
	}
}

func TestStopDuringPullCancelsTheStart(t *testing.T) {
	e := newEnv(t)
	gate := make(chan struct{})
	e.eng.PullGate = gate
	_, _ = e.svc.Create(ctx(), valid())
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	close(gate)
	e.svc.Wait()
	if c, ok := e.eng.Container("warden-survie"); ok && c.State.Running {
		t.Fatal("server started although Stop was requested during the pull")
	}
	if v := e.state(t, "survie"); v.State != servers.StateStopped {
		t.Fatalf("state = %s", v.State)
	}
}

func TestCreateRemovesLeftoverContainer(t *testing.T) {
	e := newEnv(t)
	// A container left by an earlier server with the same id (old port).
	_ = e.eng.Create(context.Background(), docker.ContainerSpec{Name: "warden-survie", HostPort: 25599})
	in := valid()
	in.Port = 25570
	if _, err := e.svc.Create(ctx(), in); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, ok := e.eng.Container("warden-survie")
	if !ok || c.Spec.HostPort != 25570 {
		t.Fatalf("container = %+v, want a fresh one on port 25570", c.Spec)
	}
}

func TestStalledPullTimesOut(t *testing.T) {
	e := newEnv(t)
	e.eng.PullGate = make(chan struct{}) // never released
	e.svc.PullTimeout = 50 * time.Millisecond
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	if v := e.state(t, "survie"); v.State != servers.StateCrashed || v.Crash != "image_pull_failed" {
		t.Fatalf("view = %+v", v)
	}
}

func TestStartDoesNotNeedTheVersionCatalog(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	e.catalogDown.Store(true)
	e.svc.Catalog = freshCatalog(e) // forget cached Java versions, like after a Warden restart
	if err := e.svc.Start(ctx(), "survie"); err != nil {
		t.Fatalf("Start needed Mojang: %v", err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.State != servers.StateStarting {
		t.Fatalf("state = %s", v.State)
	}
}

func TestDeleteSurvivesCancelledRequest(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	c, cancel := context.WithCancel(ctx())
	cancel() // the browser tab was closed mid-request
	if err := e.svc.Delete(c, "survie", "Survie"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(ctx(), "survie"); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("row still present: %v", err)
	}
}

// Two clicks on "Ajouter" at once: one entry, no error.
func TestAddSameModTwiceAtOnce(t *testing.T) {
	e := newEnv(t)
	fabric(t, e)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.svc.AddMod(ctx(), "survie", ref(t, "lithium"), "")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := e.svc.ModEntries(ctx(), "survie"); len(list) != 1 {
		t.Fatalf("entries = %+v", list)
	}
}
