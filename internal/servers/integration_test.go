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

func TestRealVanillaServer(t *testing.T) {
	ctx := audit.WithActor(context.Background(), "integration")
	port := freeMinecraftPort(t)
	dataDir := t.TempDir()
	// Run the Minecraft process as the test's user so it can write the temp data dir (CI runners are not UID 1000).
	cfg, err := config.Load(dataDir, []string{
		fmt.Sprintf("WARDEN_PORTS_MIN=%d", port), fmt.Sprintf("WARDEN_PORTS_MAX=%d", port),
		fmt.Sprintf("WARDEN_DATA_UID=%d", os.Getuid()), fmt.Sprintf("WARDEN_DATA_GID=%d", os.Getgid()),
	})
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dataDir, "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	eng, err := docker.NewMoby()
	if err != nil {
		t.Fatal(err)
	}
	cat := &mcversions.Catalog{}
	latest, _, err := cat.List(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	svc := &servers.Service{DB: db, Engine: eng, Catalog: cat, Config: &cfg.Config, DataDir: dataDir, Audit: &audit.Recorder{DB: db}}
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
