//go:build integration

package servers_test

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/audit"
	"warden/internal/config"
	"warden/internal/docker"
	"warden/internal/mcversions"
	"warden/internal/servers"
	"warden/internal/store"
)

// freeMinecraftPort finds a free TCP port at or above 25565.
func freeMinecraftPort(t *testing.T) int {
	t.Helper()
	for p := 25565; p < 25700; p++ {
		if l, err := net.Listen("tcp", fmt.Sprintf(":%d", p)); err == nil {
			_ = l.Close()
			return p
		}
	}
	t.Fatal("no free port")
	return 0
}

// realEnv wires a Service to the real Docker daemon and Mojang's catalog.
// realEnv: a Service on real Docker; extra adds WARDEN_* variables.
func realEnv(t *testing.T, extra ...string) (*servers.Service, docker.Engine, int, string) {
	t.Helper()
	port := freeMinecraftPort(t)
	dataDir := t.TempDir()
	// Run the Minecraft process as the test's user so it can write the temp data dir (CI runners are not UID 1000).
	environ := append([]string{
		fmt.Sprintf("WARDEN_PORTS_MIN=%d", port), fmt.Sprintf("WARDEN_PORTS_MAX=%d", port),
		fmt.Sprintf("WARDEN_DATA_UID=%d", os.Getuid()), fmt.Sprintf("WARDEN_DATA_GID=%d", os.Getgid()),
	}, extra...)
	cfg, err := config.Load(dataDir, environ)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dataDir, "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	eng, err := docker.NewMoby()
	if err != nil {
		t.Fatal(err)
	}
	cat := &mcversions.Catalog{}
	latest, _, err := cat.List(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	svc := &servers.Service{DB: db, Engine: eng, Catalog: cat, Config: config.NewLive(cfg, environ), DataDir: dataDir, Audit: &audit.Recorder{DB: db}}
	t.Cleanup(svc.Wait)
	return svc, eng, port, latest
}

func waitState(t *testing.T, svc *servers.Service, id, want string, within time.Duration) servers.View {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		v, err := svc.Get(audit.WithActor(context.Background(), "integration"), id)
		if err != nil {
			t.Fatal(err)
		}
		if v.State == want {
			return v
		}
		if v.State == servers.StateCrashed || time.Now().After(deadline) {
			t.Fatalf("waiting for %s: %+v", want, v)
		}
		time.Sleep(3 * time.Second)
	}
}

func TestRealVanillaServer(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	svc, eng, port, latest := realEnv(t)
	dataDir := svc.DataDir
	name := fmt.Sprintf("IT %d", time.Now().Unix())
	t.Cleanup(func() { _ = eng.Remove(context.Background(), servers.ContainerName(servers.Slugify(name))) })

	v, err := svc.Create(ctx, servers.CreateInput{Name: name, Version: latest, MemoryMB: 1024, Port: port, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("created %s (%s) on port %d", v.ID, latest, port)

	deadline := time.Now().Add(5 * time.Minute)
	for {
		v, err = svc.Get(ctx, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		if v.State == servers.StateOnline {
			break
		}
		if v.State == servers.StateCrashed || time.Now().After(deadline) {
			t.Fatalf("server did not come online: %+v", v)
		}
		time.Sleep(3 * time.Second)
	}

	out, err := svc.Command(ctx, v.ID, "list")
	if err != nil || !strings.Contains(out, "players online") {
		t.Fatalf("list: %q %v", out, err)
	}
	if out, err := svc.Command(ctx, v.ID, `/say "hello from warden"`); err != nil {
		t.Fatalf("say with quotes: %q %v", out, err)
	}

	if err := svc.Stop(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	if v, _ = svc.Get(ctx, v.ID); v.State != servers.StateStopped {
		t.Fatalf("after stop: %+v", v)
	}
	if err := svc.Delete(ctx, v.ID, name); err != nil {
		t.Fatal(err)
	}
	archives, _ := filepath.Glob(filepath.Join(dataDir, "backups", v.ID, "*.tar.zst"))
	if len(archives) != 1 {
		t.Fatalf("archives = %v", archives)
	}
	if st, _ := eng.Inspect(ctx, servers.ContainerName(v.ID)); st.Exists {
		t.Fatal("container still exists")
	}
}

func TestConfigPersistsAcrossRestart(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	svc, eng, port, latest := realEnv(t)
	name := fmt.Sprintf("Config %d", time.Now().Unix())
	t.Cleanup(func() { _ = eng.Remove(context.Background(), servers.ContainerName(servers.Slugify(name))) })
	v, err := svc.Create(ctx, servers.CreateInput{Name: name, Version: latest, MemoryMB: 1024, Port: port, EULA: true})
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, svc, v.ID, servers.StateOnline, 5*time.Minute) // first start generates server.properties

	// Edited while stopped.
	_ = svc.Stop(ctx, v.ID)
	svc.Wait()
	motd := "§aSalut : là = ok"
	if _, err := svc.UpdateConfig(ctx, v.ID, map[string]string{"difficulty": "hard", "max-players": "7", "motd": motd}); err != nil {
		t.Fatal(err)
	}
	_ = svc.Start(ctx, v.ID)
	waitState(t, svc, v.ID, servers.StateOnline, 3*time.Minute)
	c, err := svc.GetConfig(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Values["difficulty"] != "hard" || c.Values["max-players"] != "7" || c.Values["motd"] != motd {
		t.Fatalf("after restart: difficulty=%q max-players=%q motd=%q", c.Values["difficulty"], c.Values["max-players"], c.Values["motd"])
	}
	out, err := svc.Command(ctx, v.ID, "list")
	if err != nil || !strings.Contains(out, "max of 7 players") {
		t.Fatalf("max-players not effective: %q %v", out, err)
	}

	// Edited while running, then restarted.
	if _, err := svc.UpdateConfig(ctx, v.ID, map[string]string{"difficulty": "normal"}); err != nil {
		t.Fatal(err)
	}
	if v2, _ := svc.Get(ctx, v.ID); !v2.NeedsRestart {
		t.Fatal("running server should need a restart")
	}
	_ = svc.Restart(ctx, v.ID)
	svc.Wait()
	v2 := waitState(t, svc, v.ID, servers.StateOnline, 3*time.Minute)
	if v2.NeedsRestart {
		t.Fatal("still needs restart after restarting")
	}
	if c, _ := svc.GetConfig(ctx, v.ID); c.Values["difficulty"] != "normal" || c.Values["max-players"] != "7" {
		t.Fatalf("after second restart: difficulty=%q max-players=%q", c.Values["difficulty"], c.Values["max-players"])
	}
	_ = svc.Stop(ctx, v.ID)
	svc.Wait()
	if err := svc.Delete(ctx, v.ID, name); err != nil {
		t.Fatal(err)
	}
}
