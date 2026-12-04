package fake_test

import (
	"context"
	"testing"
	"time"

	"warden/internal/docker"
	"warden/internal/docker/fake"
)

func started(t *testing.T, e *fake.Engine, name string) {
	t.Helper()
	ctx := context.Background()
	if err := e.Create(ctx, docker.ContainerSpec{Name: name}); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx, name); err != nil {
		t.Fatal(err)
	}
}

func next(t *testing.T, ch <-chan docker.Event) docker.Event {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(time.Second):
		t.Fatal("no event")
		return docker.Event{}
	}
}

func TestFakeEventsDeliveredToSubscribers(t *testing.T) {
	e := fake.New()
	ctx, cancel := context.WithCancel(context.Background())
	a, err := e.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := e.Events(ctx)
	e.EmitEvent(docker.Event{Name: "warden-x", Action: "healthy"})
	if ev := next(t, a); ev.Name != "warden-x" || ev.Action != "healthy" {
		t.Fatalf("a = %+v", ev)
	}
	if ev := next(t, b); ev.Action != "healthy" {
		t.Fatalf("b = %+v", ev)
	}
	cancel()
	select {
	case _, ok := <-a:
		if ok {
			t.Fatal("event after cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("channel not closed after cancel")
	}
}

func TestFakeExitEmitsDie(t *testing.T) {
	e := fake.New()
	started(t, e, "warden-x")
	ch, _ := e.Events(context.Background())
	e.Exit("warden-x", 1)
	if ev := next(t, ch); ev.Action != "die" || ev.ExitCode != 1 || ev.Name != "warden-x" {
		t.Fatalf("ev = %+v", ev)
	}
}

func TestFakeOOMEmitsOomThenDie(t *testing.T) {
	e := fake.New()
	started(t, e, "warden-x")
	ch, _ := e.Events(context.Background())
	e.OOM("warden-x")
	if ev := next(t, ch); ev.Action != "oom" {
		t.Fatalf("first = %+v", ev)
	}
	if ev := next(t, ch); ev.Action != "die" || ev.ExitCode != 137 {
		t.Fatalf("second = %+v", ev)
	}
	st, _ := e.Inspect(context.Background(), "warden-x")
	if st.Running || !st.OOMKilled || st.ExitCode != 137 {
		t.Fatalf("state = %+v", st)
	}
}

func TestFakeStatsAndPublishedPorts(t *testing.T) {
	e := fake.New()
	e.SetStats("warden-x", docker.Stats{CPUCores: 1.5, OnlineCPUs: 4, MemUsedMB: 900, MemLimitMB: 2560})
	st, err := e.Stats(context.Background(), "warden-x")
	if err != nil || st.CPUCores != 1.5 || st.OnlineCPUs != 4 {
		t.Fatalf("%+v %v", st, err)
	}
	used, limit, err := e.MemoryUsage(context.Background(), "warden-x")
	if err != nil || used != 900 || limit != 2560 {
		t.Fatalf("%d %d %v", used, limit, err)
	}
	e.SetForeignPorts(map[int]bool{25565: true})
	ports, _ := e.PublishedPorts(context.Background())
	if ports[25565] != "foreign" || len(ports) != 1 {
		t.Fatalf("ports = %v", ports)
	}
}
