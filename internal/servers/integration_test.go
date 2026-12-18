//go:build integration

package servers_test

// Real Docker, real Minecraft. Starting a server costs about 30 s, nearly all
// of it Java and the world, so there is one world per server type: its test
// walks through it in steps. Add a step to a world before adding a world.

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"warden/internal/audit"
	"warden/internal/config"
	"warden/internal/docker"
	"warden/internal/mcversions"
	"warden/internal/servers"
	"warden/internal/store"
)

// catalog is shared: the version lists are downloaded once per run.
var catalog = &mcversions.Catalog{}

var nextPort atomic.Int32

// freeMinecraftPort finds a free TCP port above 25565, never the same twice:
// worlds run in parallel.
func freeMinecraftPort(t *testing.T) int {
	t.Helper()
	for {
		p := 25565 + int(nextPort.Add(1))
		if p >= 25640 { // the end-to-end tests start there
			t.Fatal("no free port")
		}
		if l, err := net.Listen("tcp", fmt.Sprintf(":%d", p)); err == nil {
			_ = l.Close()
			return p
		}
	}
}

func asAdmin() context.Context { return audit.WithActor(context.Background(), "integration") }

// step runs one part of a world's story. The next ones need the state it
// leaves, so a failure ends the test.
func step(t *testing.T, name string, f func(t *testing.T)) {
	t.Helper()
	if !t.Run(name, f) {
		t.FailNow()
	}
}

// online creates a server on real Docker and waits until it is online; extra
// adds WARDEN_* variables. Its container is removed when the test ends.
func online(t *testing.T, in servers.CreateInput, extra ...string) (*servers.Service, string) {
	t.Helper()
	svc, id := created(t, in, nil, extra...)
	waitState(t, svc, id, servers.StateOnline, 12*time.Minute)
	return svc, id
}

// created creates a server on real Docker without waiting for it; prepare,
// if any, runs on the service first (to stage a modpack file).
func created(t *testing.T, in servers.CreateInput, prepare func(*servers.Service, *servers.CreateInput), extra ...string) (*servers.Service, string) {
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
	svc := &servers.Service{DB: db, Engine: eng, Catalog: catalog, Config: config.NewLive(cfg, environ), DataDir: dataDir, Audit: &audit.Recorder{DB: db}}

	// Names are capped at 40 characters.
	in.Name = fmt.Sprintf("IT %.20s %d", strings.TrimPrefix(t.Name(), "Test"), time.Now().UnixNano()%1e6)
	in.Port, in.EULA = port, true
	if prepare != nil {
		prepare(svc, &in)
	}
	v, err := svc.Create(asAdmin(), in)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		svc.Wait()
		if t.Failed() {
			out, _ := exec.Command("docker", "logs", "--tail", "60", servers.ContainerName(v.ID)).CombinedOutput()
			t.Logf("container output:\n%s", out)
		}
		_ = eng.Remove(context.Background(), servers.ContainerName(v.ID))
	})
	return svc, v.ID
}

// waitView polls the server until ok says so.
func waitView(t *testing.T, svc *servers.Service, id string, within time.Duration, what string, ok func(servers.View) bool) servers.View {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		v, err := svc.Get(asAdmin(), id)
		if err != nil {
			t.Fatal(err)
		}
		if ok(v) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: %+v", what, v)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// waitState fails at once on a crash.
func waitState(t *testing.T, svc *servers.Service, id, want string, within time.Duration) servers.View {
	t.Helper()
	return waitView(t, svc, id, within, want, func(v servers.View) bool {
		if v.State != want && v.State == servers.StateCrashed {
			t.Fatalf("crashed while waiting for %s: %+v\n%s", want, v, logTail(svc, id))
		}
		return v.State == want
	})
}

// logTail is the end of Minecraft's log, to tell why a server crashed.
func logTail(svc *servers.Service, id string) string {
	b, _ := os.ReadFile(filepath.Join(svc.DataDir, "servers", id, "data", "logs", "latest.log"))
	return tail(string(b), 40)
}

func stop(t *testing.T, svc *servers.Service, id string) {
	t.Helper()
	if err := svc.Stop(asAdmin(), id); err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	waitState(t, svc, id, servers.StateStopped, 2*time.Minute)
}

func command(t *testing.T, svc *servers.Service, id, cmd string) string {
	t.Helper()
	out, err := svc.Command(asAdmin(), id, cmd)
	if err != nil {
		t.Fatalf("%s: %q %v", cmd, out, err)
	}
	return out
}

// supervise runs the crash supervisor for the rest of the test.
func supervise(t *testing.T, svc *servers.Service) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Supervise(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func countEvents(t *testing.T, svc *servers.Service, id, kind string) int {
	t.Helper()
	var n int
	if err := svc.DB.QueryRow(`SELECT COUNT(*) FROM events WHERE server_id = ? AND kind = ?`, id, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitEvent(t *testing.T, svc *servers.Service, id, kind string, within time.Duration) {
	t.Helper()
	waitView(t, svc, id, within, kind+" event", func(servers.View) bool { return countEvents(t, svc, id, kind) > 0 })
}

func countBackups(t *testing.T, svc *servers.Service, id, kind string) int {
	t.Helper()
	list, err := svc.ListBackups(asAdmin(), id)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, b := range list {
		if b.Kind == kind {
			n++
		}
	}
	return n
}
