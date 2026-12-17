package servers_test

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/klauspost/compress/zstd"

	"warden/internal/audit"
	"warden/internal/config"
	"warden/internal/docker"
	"warden/internal/docker/fake"
	"warden/internal/mcversions"
	"warden/internal/servers"
	"warden/internal/store"
)

type env struct {
	svc         *servers.Service
	eng         *fake.Engine
	dataDir     string
	catalogURL  string
	catalogHTTP *http.Client
	catalogDown *atomic.Bool
	mods        *modCatalog
}

func freshCatalog(e *env) *mcversions.Catalog {
	return &mcversions.Catalog{BaseURL: e.catalogURL, HTTP: e.catalogHTTP,
		PaperURL: e.catalogURL + "/paper", FabricURL: e.catalogURL + "/fabric", NeoForgeURL: e.catalogURL + "/neoforge"}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dataDir := t.TempDir()
	cfg, err := config.Load(dataDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dataDir, "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	down := &atomic.Bool{}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/mc/game/version_manifest_v2.json":
			_, _ = fmt.Fprintf(w, `{"latest":{"release":"26.3","snapshot":"26.4-pre-3"},"versions":[
				{"id":"26.4-pre-3","type":"snapshot","url":"%[1]s/v/snap.json","releaseTime":"2026-11-20T10:00:00Z"},
				{"id":"26.3","type":"release","url":"%[1]s/v/26.3.json","releaseTime":"2026-09-15T10:00:00Z"}]}`, srv.URL)
		case "/v/26.3.json", "/v/snap.json":
			_, _ = fmt.Fprint(w, `{"javaVersion":{"majorVersion":25}}`)
		case "/paper":
			_, _ = fmt.Fprint(w, `{"versions":{"26.3":["26.3","26.3-rc-1"]}}`)
		case "/fabric":
			_, _ = fmt.Fprint(w, `[{"version":"26.4-pre-3","stable":false},{"version":"26.3","stable":true}]`)
		case "/neoforge":
			_, _ = fmt.Fprint(w, `<metadata><versioning><versions><version>26.4.0.1-beta</version></versions></versioning></metadata>`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	eng := fake.New()
	svc := &servers.Service{
		DB: db, Engine: eng, DataDir: dataDir, Config: config.NewLive(cfg, nil),
		Catalog: &mcversions.Catalog{BaseURL: srv.URL, HTTP: srv.Client(),
			PaperURL: srv.URL + "/paper", FabricURL: srv.URL + "/fabric", NeoForgeURL: srv.URL + "/neoforge"},
		Audit: &audit.Recorder{DB: db},
	}
	mc := newModCatalog(t)
	svc.Modrinth = mc.client()
	t.Cleanup(svc.Wait)
	return &env{svc: svc, eng: eng, dataDir: dataDir, catalogURL: srv.URL, catalogHTTP: srv.Client(), catalogDown: down, mods: mc}
}

func ctx() context.Context { return audit.WithActor(context.Background(), "salim") }

func valid() servers.CreateInput {
	return servers.CreateInput{Name: "Survie", Version: "26.3", MemoryMB: 2048, Port: 25565, EULA: true}
}

func fieldErr(t *testing.T, err error) servers.FieldError {
	t.Helper()
	var fe servers.FieldError
	if !errors.As(err, &fe) {
		t.Fatalf("err = %v, want FieldError", err)
	}
	return fe
}

func (e *env) state(t *testing.T, id string) servers.View {
	t.Helper()
	v, err := e.svc.Get(ctx(), id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCreateValidation(t *testing.T) {
	e := newEnv(t)
	mod := func(f func(*servers.CreateInput)) servers.CreateInput { in := valid(); f(&in); return in }
	for _, c := range []struct {
		in          servers.CreateInput
		field, code string
	}{
		{mod(func(i *servers.CreateInput) { i.Name = "  " }), "name", "name_required"},
		{mod(func(i *servers.CreateInput) { i.Name = strings.Repeat("x", 41) }), "name", "name_too_long"},
		{mod(func(i *servers.CreateInput) { i.Version = "9.9.9" }), "version", "version_unknown"},
		{mod(func(i *servers.CreateInput) { i.MemoryMB = 256 }), "memoryMb", "memory_invalid"},
		{mod(func(i *servers.CreateInput) { i.MemoryMB = 70000 }), "memoryMb", "memory_invalid"},
		{mod(func(i *servers.CreateInput) { i.Port = 30000 }), "port", "port_out_of_range"},
		{mod(func(i *servers.CreateInput) { i.EULA = false }), "eula", "eula_required"},
	} {
		_, err := e.svc.Create(ctx(), c.in)
		if fe := fieldErr(t, err); fe.Field != c.field || fe.Code != c.code {
			t.Errorf("got %+v, want %s/%s", fe, c.field, c.code)
		}
	}
}

func TestCreateConcurrentSameName(t *testing.T) {
	e := newEnv(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := valid()
			in.Port = 25565 + i
			_, errs[i] = e.svc.Create(ctx(), in)
		}()
	}
	wg.Wait()
	taken := 0
	for _, err := range errs {
		if err != nil {
			if fe := fieldErr(t, err); fe.Code != "name_taken" {
				t.Fatalf("unexpected error %+v", fe)
			}
			taken++
		}
	}
	if taken != 1 {
		t.Fatalf("errors = %v, want exactly one name_taken", errs)
	}
}

func TestCreatePortTaken(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	in := valid()
	in.Name = "Créatif"
	if fe := fieldErr(t, func() error { _, err := e.svc.Create(ctx(), in); return err }()); fe.Field != "port" || fe.Code != "port_taken" {
		t.Fatalf("%+v", fe)
	}
}

// Warden in a container sees its data at /data; Docker mounts the server
// folders from the host, so the spec must carry host paths.
func TestCreateMountsHostPaths(t *testing.T) {
	e := newEnv(t)
	host := "/nonexistent-host/warden" // not reachable from Warden: it must never touch it
	e.svc.HostDataDir = host
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	if want := filepath.Join(host, "servers", "survie", "data"); c.Spec.DataDir != want {
		t.Fatalf("DataDir = %q, want %q", c.Spec.DataDir, want)
	}
	compose, err := os.ReadFile(filepath.Join(e.dataDir, "servers", "survie", "compose.yaml"))
	if err != nil || !strings.Contains(string(compose), host) {
		t.Fatalf("compose.yaml should use host paths: %v\n%s", err, compose)
	}
}

// endsJobAfterInspect lets the server's operation finish right after a
// request's Inspect, before the rest of its view is read.
type endsJobAfterInspect struct {
	docker.Engine
	svc *servers.Service
}

type requestKey struct{}

func (e endsJobAfterInspect) Inspect(ctx context.Context, name string) (docker.State, error) {
	st, err := e.Engine.Inspect(ctx, name)
	if ctx.Value(requestKey{}) != nil {
		e.svc.Wait()
	}
	return st, err
}

func TestViewWhileTheStartEndsIsNotStopped(t *testing.T) {
	e := newEnv(t)
	e.svc.Engine = endsJobAfterInspect{Engine: e.eng, svc: e.svc}
	v, err := e.svc.Create(context.WithValue(ctx(), requestKey{}, true), valid())
	if err != nil {
		t.Fatal(err)
	}
	if v.State != servers.StateStarting {
		t.Fatalf("state = %s", v.State)
	}
}

func TestCreateStartsContainerWithSpec(t *testing.T) {
	e := newEnv(t)
	v, err := e.svc.Create(ctx(), valid())
	if err != nil {
		t.Fatal(err)
	}
	if v.ID != "survie" || v.State != servers.StateStarting {
		t.Fatalf("view = %+v", v)
	}
	e.svc.Wait()
	c, ok := e.eng.Container("warden-survie")
	if !ok {
		t.Fatal("container not created")
	}
	s := c.Spec
	if s.Image != "itzg/minecraft-server:java25" || s.HostPort != 25565 || s.ContainerPort != 25565 ||
		s.MemoryLimitMB != 2560 || s.DataDir != filepath.Join(e.dataDir, "servers", "survie", "data") {
		t.Fatalf("spec = %+v", s)
	}
	for k, want := range map[string]string{"EULA": "TRUE", "TYPE": "VANILLA", "VERSION": "26.3", "MEMORY": "2048M", "UID": "1000", "GID": "1000", "ENABLE_RCON": "true"} {
		if s.Env[k] != want {
			t.Errorf("env %s = %q, want %q", k, s.Env[k], want)
		}
	}
	if len(s.Env["RCON_PASSWORD"]) != 64 {
		t.Errorf("RCON_PASSWORD = %q", s.Env["RCON_PASSWORD"])
	}
	if s.Labels["warden.managed"] != "true" || s.Labels["warden.server"] != "survie" {
		t.Errorf("labels = %v", s.Labels)
	}
	if h := s.Health; h == nil || strings.Join(h.Cmd, " ") != `CMD-SHELL mc-health || { grep -qE '^(enable-status=false|allowed-connection-ids=.)' /data/server.properties && rcon-cli list >/dev/null; }` || h.Interval.Seconds() != 5 || h.StartPeriod.Seconds() != 300 || h.Retries != 3 {
		t.Errorf("health = %+v", s.Health)
	}
	if st, _ := os.Stat(s.DataDir); st == nil || !st.IsDir() {
		t.Error("data dir not created")
	}
	if v := e.state(t, "survie"); v.State != servers.StateStarting {
		t.Fatalf("state = %s", v.State)
	}
	e.eng.SetHealth("warden-survie", "healthy")
	if v := e.state(t, "survie"); v.State != servers.StateOnline {
		t.Fatalf("state = %s", v.State)
	}
}

func TestCreateBackgroundFailureBecomesCrashed(t *testing.T) {
	e := newEnv(t)
	e.eng.PullErr = errors.New("registry unreachable")
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v := e.state(t, "survie")
	if v.State != servers.StateCrashed || v.Crash != "image_pull_failed" {
		t.Fatalf("view = %+v", v)
	}
}

func TestStartPortInUseBecomesCrashed(t *testing.T) {
	e := newEnv(t)
	e.eng.StartErr["warden-survie"] = docker.ErrPortInUse
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.State != servers.StateCrashed || v.Crash != "port_in_use" {
		t.Fatalf("view = %+v", v)
	}
}

func TestDefaultsPicksFirstFreePort(t *testing.T) {
	e := newEnv(t)
	for i, name := range []string{"A", "B"} {
		in := valid()
		in.Name, in.Port = name, 25565+i
		if _, err := e.svc.Create(ctx(), in); err != nil {
			t.Fatal(err)
		}
	}
	mem, port, err := e.svc.Defaults(ctx())
	if err != nil || port != 25567 || mem["vanilla"] != 2048 {
		t.Fatalf("mem=%v port=%d err=%v", mem, port, err)
	}
}

func TestStopAndStart(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.State != servers.StateStopped {
		t.Fatalf("after stop: %s", v.State)
	}
	if err := e.svc.Start(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v := e.state(t, "survie"); v.State != servers.StateStarting {
		t.Fatalf("after start: %s", v.State)
	}
	if _, err := e.svc.Get(ctx(), "nope"); !errors.Is(err, servers.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

func TestDeleteArchivesThenRemoves(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	dataDir := filepath.Join(e.dataDir, "servers", "survie", "data")
	_ = os.MkdirAll(filepath.Join(dataDir, "world"), 0o755)
	_ = os.WriteFile(filepath.Join(dataDir, "world", "level.dat"), []byte("LEVEL"), 0o644)

	if err := e.svc.Delete(ctx(), "survie", "Survie"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(e.eng.Calls, ";"), "stop warden-survie;remove warden-survie") {
		t.Fatalf("calls = %v", e.eng.Calls)
	}
	archives, _ := filepath.Glob(filepath.Join(e.dataDir, "backups", "survie", "survie-deleted-*.tar.zst"))
	if len(archives) != 1 {
		t.Fatalf("archives = %v", archives)
	}
	if !archiveHas(t, archives[0], "data/world/level.dat") {
		t.Fatal("archive lacks the world")
	}
	if _, err := os.Stat(filepath.Join(e.dataDir, "servers", "survie")); !os.IsNotExist(err) {
		t.Fatal("server dir still exists")
	}
	if _, err := e.svc.Get(ctx(), "survie"); !errors.Is(err, servers.ErrNotFound) {
		t.Fatal("row still exists")
	}
}

func archiveHas(t *testing.T, path, name string) bool {
	t.Helper()
	f, _ := os.Open(path)
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return false
		}
		if h.Name == name {
			return true
		}
	}
}

func TestDeleteConfirmMismatch(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	if fe := fieldErr(t, e.svc.Delete(ctx(), "survie", "survie")); fe.Field != "confirm" || fe.Code != "confirm_mismatch" {
		t.Fatalf("%+v", fe)
	}
	if _, err := e.svc.Get(ctx(), "survie"); err != nil {
		t.Fatal("server deleted despite mismatch")
	}
}

func TestCommandWhenStopped(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	if _, err := e.svc.Command(ctx(), "survie", "list"); !errors.Is(err, servers.ErrNotRunning) {
		t.Fatalf("err = %v", err)
	}
}

func TestCommandRunsRconCli(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	var got []string
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) { got = cmd; return "ok\n", nil }
	out, err := e.svc.Command(ctx(), "survie", `/say "hello world"`)
	if err != nil || out != "ok\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if strings.Join(got, "|") != `rcon-cli|--|say "hello world"` {
		t.Fatalf("exec = %q", got)
	}
}

func TestListShowsPlayersForOnlineServers(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		return "There are 2 of a max of 20 players online: Alex, Noor\n", nil
	}
	vs, err := e.svc.List(ctx())
	if err != nil || len(vs) != 1 || vs[0].Players == nil || vs[0].Players.Online != 2 || vs[0].Players.Max != 20 {
		t.Fatalf("views = %+v err=%v", vs, err)
	}
}

func TestAuditOnLifecycle(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	_, _ = e.svc.Command(ctx(), "survie", "list")
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	_ = e.svc.Start(ctx(), "survie")
	e.svc.Wait()
	rows, err := e.svc.DB.Query(`SELECT actor, action, target FROM audit_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var a, act, tg string
		_ = rows.Scan(&a, &act, &tg)
		got = append(got, a+":"+act+":"+tg)
	}
	if strings.Join(got, ",") != "salim:server.create:survie,salim:server.command:survie,salim:server.stop:survie,salim:server.start:survie" {
		t.Fatalf("audit = %v", got)
	}
}

// The activity log says a private message was sent, never what it said; the
// game still gets the whole command.
func TestCommandHidesPrivateTextFromTheAudit(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	var got []string
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) { got = cmd; return "", nil }
	if _, err := e.svc.Command(ctx(), "survie", "/tell Steve mon secret"); err != nil {
		t.Fatal(err)
	}
	if got[len(got)-1] != "tell Steve mon secret" {
		t.Fatalf("exec = %q", got)
	}
	var details string
	if err := e.svc.DB.QueryRow(`SELECT details FROM audit_events WHERE action = 'server.command'`).Scan(&details); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(details, "secret") || !strings.Contains(details, "tell Steve …") {
		t.Fatalf("details = %s", details)
	}
}

// A container made by an older Warden gets the restrictions at its next start.
func TestStartRebuildsAContainerWithoutRestrictions(t *testing.T) {
	e := newEnv(t)
	_, _ = e.svc.Create(ctx(), valid())
	e.svc.Wait()
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	removed := func() int {
		n := 0
		for _, c := range e.eng.Calls {
			if c == "remove warden-survie" {
				n++
			}
		}
		return n
	}
	before := removed()
	_ = e.svc.Start(ctx(), "survie")
	e.svc.Wait()
	if removed() != before {
		t.Fatal("an up-to-date container was rebuilt")
	}
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	e.eng.Soften("warden-survie")
	_ = e.svc.Start(ctx(), "survie")
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	if removed() != before+1 || !c.State.Hardened || !c.State.Running {
		t.Fatalf("calls = %v state = %+v", e.eng.Calls, c.State)
	}
}
