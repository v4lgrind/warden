//go:build integration

package docker_test

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"warden/internal/docker"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func engine(t *testing.T) docker.Engine {
	t.Helper()
	e, err := docker.NewMoby()
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func busybox(name string, port int, dataDir string) docker.ContainerSpec {
	return docker.ContainerSpec{
		Name: name, Image: "busybox:1.36",
		Cmd:      []string{"sh", "-c", "echo hello; sleep 300"},
		Labels:   map[string]string{"warden.managed": "true", "warden.test": "true"},
		HostPort: port, ContainerPort: 25565, DataDir: dataDir, MemoryLimitMB: 64,
	}
}

func TestMobyLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	e := engine(t)
	name := "warden-test-lifecycle"
	_ = e.Remove(ctx, name)
	t.Cleanup(func() { _ = e.Remove(context.Background(), name) })

	if err := e.EnsureImage(ctx, "busybox:1.36"); err != nil {
		t.Fatal(err)
	}
	if err := e.Create(ctx, busybox(name, freePort(t), t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx, name); err != nil {
		t.Fatal(err)
	}
	st, err := e.Inspect(ctx, name)
	if err != nil || !st.Exists || !st.Running || !st.Hardened {
		t.Fatalf("state = %+v err = %v", st, err)
	}
	// What the kernel really applies: no new privileges, six capabilities.
	status, err := e.Exec(ctx, name, "cat", "/proc/1/status")
	if err != nil || !strings.Contains(status, "NoNewPrivs:\t1") || !strings.Contains(status, "CapBnd:\t00000000000000eb") {
		t.Fatalf("status = %s err = %v", status, err)
	}
	if pids, err := e.Exec(ctx, name, "cat", "/sys/fs/cgroup/pids.max"); err != nil || pids != "4096\n" {
		t.Fatalf("pids.max = %q err = %v", pids, err)
	}

	var logs string
	for range 20 {
		rc, err := e.Logs(ctx, name, 10, false)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		if logs = string(b); strings.Contains(logs, "hello") {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !strings.Contains(logs, "hello") {
		t.Fatalf("logs = %q", logs)
	}
	read := func(rc io.ReadCloser, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rc.Close() }()
		b, _ := io.ReadAll(rc)
		return string(b)
	}
	if got := read(e.LogsSince(ctx, name, st.StartedAt, 10)); !strings.Contains(got, "hello") {
		t.Fatalf("since start = %q", got)
	}
	if got := read(e.LogsSince(ctx, name, time.Now().Add(time.Hour), 10)); got != "" {
		t.Fatalf("since later = %q", got)
	}

	out, err := e.Exec(ctx, name, "echo", "hi")
	if err != nil || out != "hi\n" {
		t.Fatalf("exec = %q err = %v", out, err)
	}

	if err := e.Stop(ctx, name, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.Inspect(ctx, name); st.Running {
		t.Fatal("still running after Stop")
	}
	if err := e.Remove(ctx, name); err != nil {
		t.Fatal(err)
	}
	if st, err := e.Inspect(ctx, name); err != nil || st.Exists {
		t.Fatalf("after Remove: %+v %v", st, err)
	}
	if err := e.Remove(ctx, name); err != nil {
		t.Fatalf("second Remove should be a no-op: %v", err)
	}
}

func TestMobyPortInUse(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	e := engine(t)
	port := freePort(t)
	a, b := "warden-test-port-a", "warden-test-port-b"
	for _, n := range []string{a, b} {
		_ = e.Remove(ctx, n)
		n := n
		t.Cleanup(func() { _ = e.Remove(context.Background(), n) })
	}
	_ = e.EnsureImage(ctx, "busybox:1.36")
	if err := e.Create(ctx, busybox(a, port, t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := e.Create(ctx, busybox(b, port, t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx, b); !errors.Is(err, docker.ErrPortInUse) {
		t.Fatalf("err = %v, want ErrPortInUse", err)
	}
}

func TestMobyEventsAndStats(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	e := engine(t)
	name := "warden-test-events"
	_ = e.Remove(ctx, name)
	t.Cleanup(func() { _ = e.Remove(context.Background(), name) })
	_ = e.EnsureImage(ctx, "busybox:1.36")
	spec := busybox(name, freePort(t), t.TempDir())
	// An idle shell uses well under 1 MiB once page cache is excluded: hold 8 MiB
	// in a shell variable so the used memory is measurable.
	spec.Cmd = []string{"sh", "-c", "x=$(head -c 8388608 /dev/zero | tr '\\0' a); echo ready; sleep 300"}
	if err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	evCtx, evCancel := context.WithCancel(ctx)
	defer evCancel()
	events, err := e.Events(evCtx)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx, name); err != nil {
		t.Fatal(err)
	}
	var st docker.Stats
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		st, err = e.Stats(ctx, name)
		if err != nil || st.MemUsedMB >= 4 || time.Now().After(deadline) {
			break
		}
	}
	if err != nil || st.OnlineCPUs < 1 || st.MemLimitMB != 64 || st.MemUsedMB < 4 {
		t.Fatalf("stats = %+v err = %v", st, err)
	}
	if used, limit, err := e.MemoryUsage(ctx, name); err != nil || limit != 64 || used <= 0 {
		t.Fatalf("memory = %d/%d err = %v", used, limit, err)
	}
	// A zero timeout makes Docker SIGKILL the container at once: exit 137.
	if err := e.Stop(ctx, name, 0); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	deadline := time.After(30 * time.Second)
	for !seen["die"] {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("events closed")
			}
			if ev.Name == name {
				seen[ev.Action] = true
				if ev.Action == "die" && ev.ExitCode != 137 {
					t.Fatalf("die exit = %d", ev.ExitCode)
				}
			}
		case <-deadline:
			t.Fatalf("seen = %v", seen)
		}
	}
	if !seen["start"] {
		t.Fatalf("seen = %v", seen)
	}
}

func TestMobyPublishedPorts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	e := engine(t)
	running, managed, stopped := "warden-test-foreign", "warden-test-managed", "warden-test-stopped"
	rp, mp, sp := freePort(t), freePort(t), freePort(t)
	for _, n := range []string{running, managed, stopped} {
		_ = e.Remove(ctx, n)
		n := n
		t.Cleanup(func() { _ = e.Remove(context.Background(), n) })
	}
	_ = e.EnsureImage(ctx, "busybox:1.36")
	spec := busybox(running, rp, t.TempDir())
	spec.Labels = map[string]string{"warden.test": "true"}
	if err := e.Create(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if err := e.Create(ctx, busybox(managed, mp, t.TempDir())); err != nil {
		t.Fatal(err)
	}
	if err := e.Create(ctx, busybox(stopped, sp, t.TempDir())); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{running, managed} {
		if err := e.Start(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	ports, err := e.PublishedPorts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ports[rp] != running || ports[mp] != managed || ports[sp] != stopped {
		t.Fatalf("ports = %v (running %d, managed %d, stopped %d)", ports, rp, mp, sp)
	}
}
