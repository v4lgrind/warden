package console_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"warden/internal/console"
	"warden/internal/docker"
	"warden/internal/docker/fake"
)

func TestCleanStripsAnsiAndSection(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[33m[Server] §eHello§r\x1b[0m": "[Server] Hello",
		"plain line\r":                      "plain line",
		"\x1b[38;5;208mcolour\x1b[m":        "colour",
	} {
		if got := console.Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

type collector struct {
	mu    sync.Mutex
	lines []string
}

func (c *collector) emit(l string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines = append(c.lines, l)
	return nil
}

func (c *collector) waitFor(t *testing.T, n int) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		got := append([]string(nil), c.lines...)
		c.mu.Unlock()
		if len(got) >= n {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d lines", n)
	return nil
}

func TestStreamBacklogThenFollow(t *testing.T) {
	eng := fake.New()
	_ = eng.Create(context.Background(), docker.ContainerSpec{Name: "warden-s"})
	_ = eng.Start(context.Background(), "warden-s")
	eng.Emit("warden-s", "one")
	eng.Emit("warden-s", "\x1b[32mtwo\x1b[0m")
	eng.Emit("warden-s", "three")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &collector{}
	go func() { _ = console.Stream(ctx, eng, "warden-s", 200, c.emit) }()
	c.waitFor(t, 3)
	eng.Emit("warden-s", "four")
	got := c.waitFor(t, 4)
	if len(got) != 4 || got[0] != "one" || got[1] != "two" || got[3] != "four" {
		t.Fatalf("lines = %q", got)
	}
}

func TestStreamWaitsForMissingContainer(t *testing.T) {
	eng := fake.New()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	c := &collector{}
	err := console.Stream(ctx, eng, "warden-missing", 200, c.emit)
	if err != context.DeadlineExceeded {
		t.Fatalf("err = %v", err)
	}
}

func TestNoiseLinesAreDropped(t *testing.T) {
	for _, l := range []string{
		"[14:46:53] [RCON Listener #1/INFO]: Thread RCON Client /0:0:0:0:0:0:0:1 started",
		"[14:46:53] [RCON Client /0:0:0:0:0:0:0:1 #2/INFO]: Thread RCON Client /0:0:0:0:0:0:0:1 shutting down",
	} {
		if !console.IsNoise(l) {
			t.Errorf("IsNoise(%q) = false", l)
		}
	}
	for _, l := range []string{
		"[14:46:54] [Server thread/INFO]: [Not Secure] [Rcon] Bonjour depuis Warden",
		"[14:46:51] [Server thread/INFO]: RCON running on 0.0.0.0:25575",
	} {
		if console.IsNoise(l) {
			t.Errorf("IsNoise(%q) = true", l)
		}
	}
}

func TestStreamSkipsNoise(t *testing.T) {
	eng := fake.New()
	_ = eng.Create(context.Background(), docker.ContainerSpec{Name: "warden-s"})
	_ = eng.Start(context.Background(), "warden-s")
	eng.Emit("warden-s", "[RCON Listener #1/INFO]: Thread RCON Client /127.0.0.1 started")
	eng.Emit("warden-s", "kept")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &collector{}
	go func() { _ = console.Stream(ctx, eng, "warden-s", 200, c.emit) }()
	if got := c.waitFor(t, 1); got[0] != "kept" {
		t.Fatalf("lines = %q", got)
	}
}
