package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"warden/internal/api"
	"warden/internal/config"
	"warden/internal/docker/fake"
	"warden/internal/mcversions"
	"warden/internal/servers"
)

func catalogServer(t *testing.T, up bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/mc/game/version_manifest_v2.json":
			_, _ = fmt.Fprintf(w, `{"latest":{"release":"26.3","snapshot":"26.4-pre-3"},"versions":[
				{"id":"26.4-pre-3","type":"snapshot","url":"%[1]s/v/s.json","releaseTime":"2026-11-20T10:00:00Z"},
				{"id":"26.3","type":"release","url":"%[1]s/v/r.json","releaseTime":"2026-09-15T10:00:00Z"}]}`, srv.URL)
		case "/paper":
			_, _ = fmt.Fprint(w, `{"versions":{"26.3":["26.3","26.3-rc-1"]}}`)
		case "/fabric":
			_, _ = fmt.Fprint(w, `[{"version":"26.4-pre-3","stable":false},{"version":"26.3","stable":true}]`)
		default:
			_, _ = fmt.Fprint(w, `{"javaVersion":{"majorVersion":25}}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type serversEnv struct {
	d      api.Deps
	h      http.Handler
	cookie *http.Cookie
	eng    *fake.Engine
	svc    *servers.Service
}

func newServersEnv(t *testing.T, catalogUp bool) *serversEnv {
	t.Helper()
	d, db := authDeps(t)
	dataDir := t.TempDir()
	cfg, err := config.Load(dataDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := catalogServer(t, catalogUp)
	cat := &mcversions.Catalog{BaseURL: cs.URL, HTTP: cs.Client(), PaperURL: cs.URL + "/paper", FabricURL: cs.URL + "/fabric"}
	eng := fake.New()
	svc := &servers.Service{DB: db, Engine: eng, Catalog: cat, Config: config.NewLive(cfg, nil), DataDir: dataDir, Audit: d.Audit}
	t.Cleanup(svc.Wait)
	d.Servers, d.Catalog = svc, cat
	h := api.NewRouter(d)
	return &serversEnv{d: d, h: h, cookie: setupAdmin(t, h), eng: eng, svc: svc}
}

func (e *serversEnv) do(t *testing.T, method, path, body string) (int, map[string]any, []any) {
	t.Helper()
	rec := send(t, e.h, req{method: method, path: path, body: body, cookie: e.cookie})
	var obj map[string]any
	var arr []any
	if rec.Body.Len() > 0 {
		if rec.Body.Bytes()[0] == '[' {
			_ = json.Unmarshal(rec.Body.Bytes(), &arr)
		} else {
			_ = json.Unmarshal(rec.Body.Bytes(), &obj)
		}
	}
	return rec.Code, obj, arr
}

const createBody = `{"name":"Survie","version":"26.3","memoryMb":2048,"port":25565,"eula":true}`

func TestServersCRUDFlow(t *testing.T) {
	e := newServersEnv(t, true)
	code, obj, _ := e.do(t, "POST", "/api/servers", createBody)
	if code != 202 || obj["id"] != "survie" || obj["state"] != "starting" || obj["mcVersion"] != "26.3" {
		t.Fatalf("create: %d %v", code, obj)
	}
	e.svc.Wait()
	_, _, list := e.do(t, "GET", "/api/servers", "")
	if len(list) != 1 || list[0].(map[string]any)["state"] != "starting" {
		t.Fatalf("list: %v", list)
	}
	e.eng.SetHealth("warden-survie", "healthy")
	e.eng.ExecFunc = func(string, []string) (string, error) {
		return "There are 1 of a max of 20 players online: Alex\n", nil
	}
	code, obj, _ = e.do(t, "GET", "/api/servers/survie", "")
	players, _ := obj["players"].(map[string]any)
	if code != 200 || obj["state"] != "online" || players["online"] != 1.0 || players["max"] != 20.0 || obj["memory"] != nil {
		t.Fatalf("get: %d %v", code, obj)
	}
	if code, _, _ := e.do(t, "POST", "/api/servers/survie/stop", ""); code != 202 {
		t.Fatalf("stop: %d", code)
	}
	e.svc.Wait()
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie", ""); obj["state"] != "stopped" {
		t.Fatalf("after stop: %v", obj)
	}
	if code, _, _ := e.do(t, "POST", "/api/servers/survie/start", ""); code != 202 {
		t.Fatalf("start: %d", code)
	}
	e.svc.Wait()
	if code, _, _ := e.do(t, "POST", "/api/servers/survie/restart", ""); code != 202 {
		t.Fatalf("restart: %d", code)
	}
	e.svc.Wait()
	if code, obj, _ := e.do(t, "DELETE", "/api/servers/survie", `{"confirm":"nope"}`); code != 422 || obj["error"].(map[string]any)["code"] != "confirm_mismatch" {
		t.Fatalf("delete mismatch: %d %v", code, obj)
	}
	if code, _, _ := e.do(t, "DELETE", "/api/servers/survie", `{"confirm":"Survie"}`); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, _, list := e.do(t, "GET", "/api/servers", ""); len(list) != 0 {
		t.Fatalf("list after delete: %v", list)
	}
}

func TestCrashedServerJSON(t *testing.T) {
	e := newServersEnv(t, true)
	e.eng.PullErr = fmt.Errorf("offline")
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	_, obj, _ := e.do(t, "GET", "/api/servers/survie", "")
	crash, _ := obj["crash"].(map[string]any)
	if obj["state"] != "crashed" || crash["reason"] != "image_pull_failed" || obj["players"] != nil {
		t.Fatalf("%v", obj)
	}
}

func TestCreateValidationIs422(t *testing.T) {
	e := newServersEnv(t, true)
	rec := send(t, e.h, req{method: "POST", path: "/api/servers", cookie: e.cookie,
		body: `{"name":"Survie","version":"26.3","memoryMb":2048,"port":25565,"eula":false}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"eula_required","field":"eula"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestUnknownServerIs404(t *testing.T) {
	e := newServersEnv(t, true)
	for _, r := range []req{
		{method: "GET", path: "/api/servers/nope"},
		{method: "POST", path: "/api/servers/nope/start"},
		{method: "DELETE", path: "/api/servers/nope", body: `{"confirm":"x"}`},
	} {
		r.cookie = e.cookie
		if rec := send(t, e.h, r); rec.Code != 404 || body(rec) != `{"error":{"code":"not_found"}}` {
			t.Fatalf("%s %s: %d %s", r.method, r.path, rec.Code, body(rec))
		}
	}
}

func TestDefaultsEndpoint(t *testing.T) {
	e := newServersEnv(t, true)
	code, obj, _ := e.do(t, "GET", "/api/servers/defaults", "")
	mem, _ := obj["memoryMb"].(map[string]any)
	if code != 200 || obj["port"] != 25565.0 || mem["neoforge"] != 4096.0 {
		t.Fatalf("%d %v", code, obj)
	}
	if obj["backupSchedule"] != "0 4 * * *" || obj["backupKeep"] != 7.0 {
		t.Fatalf("backup defaults: %v", obj)
	}
	if obj["cfKey"] != false {
		t.Fatalf("cfKey = %v", obj["cfKey"])
	}
}

func TestVersionsEndpoint(t *testing.T) {
	e := newServersEnv(t, true)
	rec := send(t, e.h, req{method: "GET", path: "/api/versions", cookie: e.cookie})
	var got struct {
		Latest   string `json:"latest"`
		Versions []struct{ ID, Type string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != 200 || got.Latest != "26.3" || len(got.Versions) != 1 || got.Versions[0].ID != "26.3" {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	rec = send(t, e.h, req{method: "GET", path: "/api/versions?snapshots=1", cookie: e.cookie})
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if len(got.Versions) != 2 || got.Versions[0].Type != "snapshot" {
		t.Fatalf("%s", body(rec))
	}
}

func TestCatalogDownIs502(t *testing.T) {
	e := newServersEnv(t, false)
	if rec := send(t, e.h, req{method: "GET", path: "/api/versions", cookie: e.cookie}); rec.Code != 502 || body(rec) != `{"error":{"code":"catalog_unavailable"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if rec := send(t, e.h, req{method: "POST", path: "/api/servers", cookie: e.cookie, body: createBody}); rec.Code != 502 {
		t.Fatalf("create with catalog down: %d %s", rec.Code, body(rec))
	}
}

func TestDockerUnavailableIs503(t *testing.T) {
	d, _ := authDeps(t)
	h := api.NewRouter(d) // no Servers: Docker unreachable at startup
	c := setupAdmin(t, h)
	if rec := send(t, h, req{method: "GET", path: "/api/servers", cookie: c}); rec.Code != 503 || body(rec) != `{"error":{"code":"docker_unavailable"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if rec := send(t, h, req{method: "GET", path: "/api/health"}); rec.Code != 200 {
		t.Fatalf("health %d", rec.Code)
	}
}

func TestServersRequireAuth(t *testing.T) {
	e := newServersEnv(t, true)
	if rec := send(t, e.h, req{method: "GET", path: "/api/servers"}); rec.Code != 401 {
		t.Fatalf("%d", rec.Code)
	}
}

func TestVersionsEndpointByType(t *testing.T) {
	e := newServersEnv(t, true)
	rec := send(t, e.h, req{method: "GET", path: "/api/versions?type=paper", cookie: e.cookie})
	var got struct {
		Latest   string `json:"latest"`
		Versions []struct{ ID string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != 200 || got.Latest != "26.3" || len(got.Versions) != 1 {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if rec := send(t, e.h, req{method: "GET", path: "/api/versions?type=spigot", cookie: e.cookie}); rec.Code != 400 || body(rec) != `{"error":{"code":"type_invalid"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestCreatePaperServerThroughAPI(t *testing.T) {
	e := newServersEnv(t, true)
	code, obj, _ := e.do(t, "POST", "/api/servers", `{"name":"Survie","type":"paper","version":"26.3","memoryMb":2048,"port":25565,"eula":true}`)
	if code != 202 || obj["type"] != "paper" {
		t.Fatalf("%d %v", code, obj)
	}
}

func TestCurseForgeKeyReachesExistingContainers(t *testing.T) {
	e := newServersEnv(t, true)
	e.d.Settings = e.svc.Config
	e.h = api.NewRouter(e.d)
	if code, _, _ := e.do(t, "POST", "/api/servers", createBody); code != 202 {
		t.Fatalf("create: %d", code)
	}
	e.svc.Wait()
	if code, _, _ := e.do(t, "PATCH", "/api/settings", `{"curseforge.api_key":"$2a$10$newkey"}`); code != 200 {
		t.Fatalf("patch: %d", code)
	}
	if code, _, _ := e.do(t, "POST", "/api/servers/survie/restart", ""); code != 202 {
		t.Fatalf("restart: %d", code)
	}
	e.svc.Wait()
	if c, _ := e.eng.Container("warden-survie"); c.Spec.Env["CF_API_KEY"] != "$2a$10$newkey" {
		t.Fatal("the container kept its old CurseForge key")
	}
}
