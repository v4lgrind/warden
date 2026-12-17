//go:build integration

package servers_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/servers"
)

// TestVanillaWorld: console, options of the generated world, compose.yaml
// without Warden, settings, and the archive kept when the server is deleted.
func TestVanillaWorld(t *testing.T) {
	t.Parallel()
	ctx := asAdmin()
	latest, _, err := catalog.List(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	svc, id := online(t, servers.CreateInput{Version: latest, MemoryMB: 1024,
		World: map[string]string{"hardcore": "true", "level-seed": "20261203"}})
	data := filepath.Join(svc.DataDir, "servers", id, "data")

	step(t, "console", func(t *testing.T) {
		if out := command(t, svc, id, "list"); !strings.Contains(out, "players online") {
			t.Fatalf("list: %q", out)
		}
		command(t, svc, id, `/say "hello from warden"`)
	})

	// Options chosen at creation reach the world Minecraft generates, and are fixed afterwards.
	step(t, "world options", func(t *testing.T) {
		c, err := svc.GetConfig(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !c.WorldExists || c.Values["hardcore"] != "true" || c.Values["level-seed"] != "20261203" {
			t.Fatalf("worldExists=%v hardcore=%q seed=%q", c.WorldExists, c.Values["hardcore"], c.Values["level-seed"])
		}
		if !levelDatHardcore(t, filepath.Join(data, "world", "level.dat")) {
			t.Fatal("level.dat: the generated world is not hardcore")
		}
		if out := command(t, svc, id, "seed"); !strings.Contains(out, "20261203") {
			t.Fatalf("seed: %q", out)
		}
		_, err = svc.UpdateConfig(ctx, id, map[string]string{"hardcore": "false"})
		var fe servers.FieldError
		if !errors.As(err, &fe) || fe.Code != "config.world_fixed" {
			t.Fatalf("changing hardcore on the existing world: %v", err)
		}
	})

	stop(t, svc, id)
	step(t, "compose.yaml runs it without Warden", func(t *testing.T) { composeRuns(t, svc, id, data) })

	// Warden takes the server back, with settings edited while it was stopped.
	step(t, "settings edited while stopped", func(t *testing.T) {
		motd := "§aSalut : là = ok"
		if _, err := svc.UpdateConfig(ctx, id, map[string]string{"difficulty": "hard", "max-players": "7", "motd": motd}); err != nil {
			t.Fatal(err)
		}
		if err := svc.Start(ctx, id); err != nil {
			t.Fatal(err)
		}
		waitState(t, svc, id, servers.StateOnline, 3*time.Minute)
		c, err := svc.GetConfig(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if c.Values["difficulty"] != "hard" || c.Values["max-players"] != "7" || c.Values["motd"] != motd {
			t.Fatalf("after restart: difficulty=%q max-players=%q motd=%q", c.Values["difficulty"], c.Values["max-players"], c.Values["motd"])
		}
		if out := command(t, svc, id, "list"); !strings.Contains(out, "max of 7 players") {
			t.Fatalf("max-players not effective: %q", out)
		}
	})

	step(t, "settings edited while running", func(t *testing.T) {
		if _, err := svc.UpdateConfig(ctx, id, map[string]string{"difficulty": "normal"}); err != nil {
			t.Fatal(err)
		}
		if v, _ := svc.Get(ctx, id); !v.NeedsRestart {
			t.Fatal("running server should need a restart")
		}
		if err := svc.Restart(ctx, id); err != nil {
			t.Fatal(err)
		}
		svc.Wait()
		if v := waitState(t, svc, id, servers.StateOnline, 3*time.Minute); v.NeedsRestart {
			t.Fatal("still needs restart after restarting")
		}
		if c, _ := svc.GetConfig(ctx, id); c.Values["difficulty"] != "normal" || c.Values["max-players"] != "7" {
			t.Fatalf("after second restart: difficulty=%q max-players=%q", c.Values["difficulty"], c.Values["max-players"])
		}
	})

	step(t, "delete keeps an archive", func(t *testing.T) {
		stop(t, svc, id)
		v, err := svc.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.Delete(ctx, id, v.Name); err != nil {
			t.Fatal(err)
		}
		if archives, _ := filepath.Glob(filepath.Join(svc.DataDir, "backups", id, "*.tar.zst")); len(archives) != 1 {
			t.Fatalf("archives = %v", archives)
		}
		if st, _ := svc.Engine.Inspect(ctx, servers.ContainerName(id)); st.Exists {
			t.Fatal("container still exists")
		}
	})
}

// composeRuns starts the stopped server from its compose.yaml alone.
func composeRuns(t *testing.T, svc *servers.Service, id, data string) {
	t.Helper()
	marker := filepath.Join(data, "world", "warden-marker.txt")
	if err := os.WriteFile(marker, []byte("same world"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(svc.DataDir, "servers", id, "compose.yaml")
	project := "warden-compose-test-" + id
	compose := func(args ...string) string {
		out, err := exec.Command("docker", append([]string{"compose", "-p", project, "-f", file}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker compose %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	// Warden's own stopped container holds the name: compose must not need it.
	if err := svc.Engine.Remove(context.Background(), servers.ContainerName(id)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "compose", "-p", project, "-f", file, "down").Run() })
	compose("up", "-d")

	waitView(t, svc, id, 6*time.Minute, "a healthy compose server", func(servers.View) bool {
		out := compose("ps", "--format", "{{.Health}}")
		return strings.Contains(out, "healthy") && !strings.Contains(out, "unhealthy")
	})
	if got, err := os.ReadFile(marker); err != nil || string(got) != "same world" {
		t.Fatalf("world under compose: %q, %v", got, err)
	}
	if logs := compose("logs"); !strings.Contains(logs, "Preparing level \"world\"") {
		t.Fatalf("compose server did not load the world:\n%s", logs)
	}
	compose("down")
}

// levelDatHardcore reads the byte tag "hardcore" of an uncompressed NBT level.dat.
func levelDatHardcore(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	// TAG_Byte (1), name length 8, "hardcore", value.
	tag := append([]byte{1, 0, 8}, "hardcore"...)
	i := bytes.Index(b, tag)
	if i < 0 || i+len(tag) >= len(b) {
		t.Fatal("level.dat has no hardcore tag")
	}
	return b[i+len(tag)] == 1
}
