package api_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"warden/internal/config"
	"warden/internal/modrinth"
)

// moddedAPI: a Fabric server "survie", a fake Modrinth, and a hand-copied jar with an icon.
func moddedAPI(t *testing.T) *serversEnv {
	t.Helper()
	e := newServersEnv(t, true)
	if code, obj, _ := e.do(t, "POST", "/api/servers", `{"name":"Survie","type":"fabric","version":"26.3","memoryMb":3072,"port":25565,"eula":true}`); code != 202 {
		t.Fatalf("create %d %v", code, obj)
	}
	e.svc.Wait()
	mr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/version_files":
			_, _ = w.Write([]byte(`{}`))
			return
		case "/v2/project/lithium/version", "/v2/project/gvQqBUqZ/version":
			_, _ = w.Write([]byte(`[{"id":"lit-263","project_id":"gvQqBUqZ","version_number":"0.15.2","version_type":"release",
				"date_published":"2026-11-01T00:00:00Z","game_versions":["26.3"],"loaders":["fabric"],
				"dependencies":[{"project_id":"P7dR8mSH","dependency_type":"required"}],
				"files":[{"filename":"lithium-0.15.2.jar","primary":true,"hashes":{"sha1":"aa"}}]}]`))
			return
		case "/v2/project/P7dR8mSH/version", "/v2/project/fabric-api/version":
			_, _ = w.Write([]byte(`[{"id":"fapi-263","project_id":"P7dR8mSH","version_number":"0.140.0","version_type":"release",
				"date_published":"2026-11-01T00:00:00Z","game_versions":["26.3"],"loaders":["fabric"],"dependencies":[],
				"files":[{"filename":"fabric-api-0.140.0.jar","primary":true,"hashes":{"sha1":"bb"}}]}]`))
			return
		case "/v2/project/down/version":
			w.WriteHeader(http.StatusBadRequest)
			return
		case "/v2/project/oldmod/version":
			_, _ = w.Write([]byte(`[]`))
			return
		case "/v2/version/lit-263":
			_, _ = w.Write([]byte(`{"id":"lit-263","project_id":"gvQqBUqZ","version_number":"0.15.2","version_type":"release",
				"date_published":"2026-11-01T00:00:00Z","game_versions":["26.3"],"loaders":["fabric"],
				"dependencies":[{"project_id":"P7dR8mSH","dependency_type":"required"}],
				"files":[{"filename":"lithium-0.15.2.jar","primary":true,"hashes":{"sha1":"aa"}}]}`))
			return
		case "/v2/projects":
			_, _ = w.Write([]byte(`[{"id":"gvQqBUqZ","slug":"lithium","title":"Lithium","project_type":"mod"},
				{"id":"P7dR8mSH","slug":"fabric-api","title":"Fabric API","project_type":"mod"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"hits":[
			{"slug":"lithium","project_id":"gvQqBUqZ","title":"Lithium","author":"jellysquid","description":"Fast","icon_url":"https://cdn.modrinth.com/l.png","downloads":10,"server_side":"optional"},
			{"slug":"chunky","project_id":"fALzjamp","title":"Chunky","author":"pop4959","description":"Pregen","icon_url":"","downloads":5,"server_side":"required"}]}`))
	}))
	t.Cleanup(mr.Close)
	e.svc.Modrinth = &modrinth.Client{BaseURL: mr.URL, HTTP: mr.Client(), UserAgent: "warden/test"}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("fabric.mod.json")
	_, _ = w.Write([]byte(`{"id":"handmade","name":"Handmade","version":"1.0","icon":"i.png"}`))
	w, _ = zw.Create("i.png")
	_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nicon"))
	_ = zw.Close()
	dir := filepath.Join(e.svc.DataDir, "servers", "survie", "data", "mods")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "handmade.jar"), buf.Bytes(), 0o644)
	return e
}

func TestModsAPIRoundTrip(t *testing.T) {
	e := moddedAPI(t)
	code, out := raw(t, e, "POST", "/api/servers/survie/mods", "application/json", `{"input":"https://modrinth.com/mod/lithium","label":"Lithium"}`)
	if code != 201 || !strings.Contains(out, `"ref":"lithium:lit-263"`) || !strings.Contains(out, `"label":"Lithium"`) || !strings.Contains(out, `"versionLabel":"0.15.2"`) {
		t.Fatalf("add %d %s", code, out)
	}
	code, obj, _ := e.do(t, "GET", "/api/servers/survie/mods", "")
	entries, _ := obj["entries"].([]any)
	installed, _ := obj["installed"].([]any)
	if code != 200 || len(entries) != 2 || len(installed) != 1 || obj["folder"] != "mods" || obj["pending"] != 2.0 {
		t.Fatalf("mods %d %v", code, obj)
	}
	jar := installed[0].(map[string]any)
	if jar["file"] != "handmade.jar" || jar["origin"] != "manual" || jar["name"] != "Handmade" || jar["hasIcon"] != true {
		t.Fatalf("installed = %v", jar)
	}
	eid := entries[0].(map[string]any)["id"].(float64)
	path := fmt.Sprintf("/api/servers/survie/mods/entries/%d", int64(eid))
	if code, out := raw(t, e, "GET", path+"/remove-preview", "", ""); code != 200 || out != `{"dependencies":["Fabric API"]}` {
		t.Fatalf("remove preview %d %s", code, out)
	}
	if code, out := raw(t, e, "PATCH", path, "application/json", `{"enabled":false}`); code != 204 {
		t.Fatalf("disable entry %d %s", code, out)
	}
	if code, out := raw(t, e, "DELETE", path, "", ""); code != 204 {
		t.Fatalf("delete entry %d %s", code, out)
	}
	r := httptest.NewRequest("GET", "/api/servers/survie/mods/files/handmade.jar/icon", nil)
	r.AddCookie(e.cookie)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(rec.Body.String(), "\x89PNG") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "max-age=3600") {
		t.Fatalf("icon %d %v", rec.Code, rec.Header())
	}
	if code, out := raw(t, e, "PATCH", "/api/servers/survie/mods/files/handmade.jar", "application/json", `{"enabled":false}`); code != 204 {
		t.Fatalf("disable file %d %s", code, out)
	}
	if code, out := raw(t, e, "DELETE", "/api/servers/survie/mods/files/handmade.jar.disabled", "", ""); code != 204 {
		t.Fatalf("delete file %d %s", code, out)
	}
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie/mods", ""); len(obj["installed"].([]any)) != 0 || len(obj["entries"].([]any)) != 0 {
		t.Fatalf("after %v", obj)
	}
}

func TestModsSearchMarksAdded(t *testing.T) {
	e := moddedAPI(t)
	_, _ = raw(t, e, "POST", "/api/servers/survie/mods", "application/json", `{"input":"lithium"}`)
	code, _, arr := e.do(t, "GET", "/api/servers/survie/mods/search?q=fast&limit=10", "")
	if code != 200 || len(arr) != 2 {
		t.Fatalf("search %d %v", code, arr)
	}
	l, c := arr[0].(map[string]any), arr[1].(map[string]any)
	if l["slug"] != "lithium" || l["added"] != true || c["slug"] != "chunky" || c["added"] != false || l["title"] != "Lithium" {
		t.Fatalf("hits = %v", arr)
	}
}

func TestModsAPIErrors(t *testing.T) {
	e := moddedAPI(t)
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods", "application/json", `{"input":"down"}`); code != 502 ||
		out != `{"error":{"code":"mods_api_unreachable"}}` {
		t.Fatalf("unreachable %d %s", code, out)
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods", "application/json", `{"input":"oldmod"}`); code != 422 ||
		out != `{"error":{"code":"mods_no_compatible_version","field":"oldmod"}}` {
		t.Fatalf("no compatible %d %s", code, out)
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods", "application/json", `{"input":"https://evil.example/mod/x"}`); code != 422 ||
		out != `{"error":{"code":"mod_ref_invalid","field":"input"}}` {
		t.Fatalf("bad ref %d %s", code, out)
	}
	if code, out := raw(t, e, "DELETE", "/api/servers/survie/mods/entries/999", "", ""); code != 404 {
		t.Fatalf("unknown entry %d %s", code, out)
	}
	if code, out := raw(t, e, "PATCH", "/api/servers/survie/mods/entries/abc", "application/json", `{"enabled":true}`); code != 404 {
		t.Fatalf("bad entry id %d %s", code, out)
	}
	if code, out := raw(t, e, "DELETE", "/api/servers/survie/mods/files/..%2Fwarden.db", "", ""); code != 404 {
		t.Fatalf("traversal %d %s", code, out)
	}
	// Vanilla takes no mods.
	if code, _, _ := e.do(t, "POST", "/api/servers", `{"name":"Vanille","version":"26.3","memoryMb":2048,"port":25566,"eula":true}`); code != 202 {
		t.Fatal(code)
	}
	e.svc.Wait()
	if code, out := raw(t, e, "POST", "/api/servers/vanille/mods", "application/json", `{"input":"lithium"}`); code != 409 || !strings.Contains(out, "not_moddable") {
		t.Fatalf("vanilla %d %s", code, out)
	}
	// Only a modpack has pack mods to leave out.
	if code, out := raw(t, e, "PATCH", "/api/servers/survie/mods/pack/1023913", "application/json", `{"enabled":false}`); code != 422 ||
		out != `{"error":{"code":"not_a_pack","field":"projectId"}}` {
		t.Fatalf("not a pack %d %s", code, out)
	}
	if code, out := raw(t, e, "PATCH", "/api/servers/survie/mods/pack/1023913", "application/json", `{}`); code != 422 || !strings.Contains(out, "enabled_required") {
		t.Fatalf("no body %d %s", code, out)
	}
}

func TestViewCarriesModsSummary(t *testing.T) {
	e := moddedAPI(t)
	_, obj, _ := e.do(t, "GET", "/api/servers/survie", "")
	mods, _ := obj["mods"].(map[string]any)
	if mods == nil || mods["loader"] != "fabric" || mods["count"] != nil || mods["pack"] != nil {
		t.Fatalf("before a start: %v", obj["mods"])
	}
	// The supervisor counts the jars when a start is seen healthy (servers tests).
	_, _ = e.svc.DB.Exec(`UPDATE servers SET mod_count = 1 WHERE id = 'survie'`)
	_, _, list := e.do(t, "GET", "/api/servers", "")
	mods, _ = list[0].(map[string]any)["mods"].(map[string]any)
	if mods == nil || mods["count"] != 1.0 {
		t.Fatalf("after a start: %v", mods)
	}
	if code, _, _ := e.do(t, "POST", "/api/servers", `{"name":"Vanille","version":"26.3","memoryMb":2048,"port":25566,"eula":true}`); code != 202 {
		t.Fatal(code)
	}
	e.svc.Wait()
	if _, obj, _ := e.do(t, "GET", "/api/servers/vanille", ""); obj["mods"] != nil {
		t.Fatalf("vanilla mods = %v", obj["mods"])
	}
}

const cfTestKey = "$2a$10$cfAPItestSECRET"

// withCurseForge gives the server a CurseForge key and a fake CurseForge.
func withCurseForge(t *testing.T, e *serversEnv) string {
	t.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile("../curseforge/testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	cf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != cfTestKey {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/v1/mods/search":
			_, _ = w.Write(read("search.json"))
		case "/v1/mods/531761":
			_, _ = w.Write(read("mod.json"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(cf.Close)
	environ := []string{"WARDEN_CURSEFORGE_API_KEY=" + cfTestKey}
	cfg, err := config.Load(e.svc.DataDir, environ)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Config = config.NewLive(cfg, environ)
	e.svc.CurseForgeURL = cf.URL
	return cf.URL
}

func TestSearchCurseForgeSource(t *testing.T) {
	e := moddedAPI(t)
	withCurseForge(t, e)
	code, _, arr := e.do(t, "GET", "/api/servers/survie/mods/search?q=waystones&source=curseforge", "")
	if code != 200 || len(arr) == 0 {
		t.Fatalf("search %d %v", code, arr)
	}
	h := arr[0].(map[string]any)
	if h["source"] != "curseforge" || h["projectId"] != "245755" || h["slug"] != "waystones" || h["distributable"] != true || h["added"] != false ||
		h["title"] == "" || h["iconUrl"] == "" {
		t.Fatalf("hit = %v", h)
	}
	code, _, arr = e.do(t, "GET", "/api/servers/survie/mods/search?q=fast", "")
	if code != 200 || arr[0].(map[string]any)["source"] != "modrinth" || arr[0].(map[string]any)["distributable"] != true {
		t.Fatalf("modrinth search %d %v", code, arr)
	}
}

func TestSearchCurseForgeNoKey(t *testing.T) {
	e := moddedAPI(t)
	code, out := raw(t, e, "GET", "/api/servers/survie/mods/search?q=x&source=curseforge", "", "")
	if code != 409 || out != `{"error":{"code":"curseforge_key_missing"}}` {
		t.Fatalf("%d %s", code, out)
	}
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie/mods", ""); obj["cfKey"] != false {
		t.Fatalf("cfKey = %v", obj["cfKey"])
	}
}

func TestCheckNowRateLimited(t *testing.T) {
	e := moddedAPI(t)
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods/check", "", ""); code != 204 {
		t.Fatalf("check %d %s", code, out)
	}
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie/mods", ""); obj["checkedAt"] == nil {
		t.Fatalf("checkedAt = %v", obj["checkedAt"])
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods/check", "", ""); code != 429 || out != `{"error":{"code":"mods_check_too_soon"}}` {
		t.Fatalf("second check %d %s", code, out)
	}
}

func TestUpdatesEndpointRestartNeeded(t *testing.T) {
	e := moddedAPI(t)
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods", "application/json", `{"input":"lithium"}`); code != 201 {
		t.Fatalf("add %d %s", code, out)
	}
	_, _ = e.svc.DB.Exec(`UPDATE mod_entries SET ref = 'lithium:lit-old', version_id = 'lit-old', version_label = '0.14.0',
		update_version_id = 'lit-263', update_label = '0.15.2' WHERE ref = 'lithium:lit-263'`)
	code, out := raw(t, e, "POST", "/api/servers/survie/mods/updates/preview", "application/json", `{"entryIds":[]}`)
	if code != 200 || !strings.Contains(out, `{"name":"Lithium","from":"0.14.0","to":"0.15.2"}`) {
		t.Fatalf("preview %d %s", code, out)
	}
	code, out = raw(t, e, "POST", "/api/servers/survie/mods/updates", "application/json", `{"entryIds":[]}`)
	if code != 200 || out != `{"restartNeeded":true}` {
		t.Fatalf("update %d %s", code, out)
	}
}

func TestLinkAndAdoptEndpoints(t *testing.T) {
	e := moddedAPI(t)
	base := "/api/servers/survie/mods/files/handmade.jar"
	if code, out := raw(t, e, "PUT", base+"/link", "application/json", `{"source":"modrinth","projectId":"lithium"}`); code != 204 {
		t.Fatalf("link %d %s", code, out)
	}
	_, obj, _ := e.do(t, "GET", "/api/servers/survie/mods", "")
	p, _ := obj["installed"].([]any)[0].(map[string]any)["project"].(map[string]any)
	if p["title"] != "Lithium" || p["linked"] != true {
		t.Fatalf("project = %v", p)
	}
	if code, out := raw(t, e, "POST", base+"/adopt", "", ""); code != 204 {
		t.Fatalf("adopt %d %s", code, out)
	}
	_, obj, _ = e.do(t, "GET", "/api/servers/survie/mods", "")
	if len(obj["entries"].([]any)) != 2 || obj["installed"].([]any)[0].(map[string]any)["file"] != "handmade.jar.disabled" {
		t.Fatalf("after adopt %v", obj)
	}
	if code, out := raw(t, e, "DELETE", base+".disabled/link", "", ""); code != 204 {
		t.Fatalf("unlink %d %s", code, out)
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods/files/nope.jar/adopt", "", ""); code != 404 {
		t.Fatalf("unknown file %d %s", code, out)
	}
}

func TestModsAuditHasNoSecrets(t *testing.T) {
	e := moddedAPI(t)
	cfURL := withCurseForge(t, e)
	_, _ = raw(t, e, "GET", "/api/servers/survie/mods/search?q=waystones&source=curseforge", "", "")
	if code, out := raw(t, e, "PUT", "/api/servers/survie/mods/files/handmade.jar/link", "application/json", `{"source":"curseforge","projectId":"531761"}`); code != 204 {
		t.Fatalf("link %d %s", code, out)
	}
	_, _ = raw(t, e, "POST", "/api/servers/survie/mods/check", "", "")
	var audit, events string
	_ = e.svc.DB.QueryRow(`SELECT COALESCE(GROUP_CONCAT(COALESCE(details, '')), '') FROM audit_events`).Scan(&audit)
	_ = e.svc.DB.QueryRow(`SELECT COALESCE(GROUP_CONCAT(COALESCE(details, '')), '') FROM events`).Scan(&events)
	host := strings.TrimPrefix(cfURL, "http://")
	for _, leak := range []string{"cfAPItestSECRET", host} {
		if strings.Contains(audit, leak) || strings.Contains(events, leak) {
			t.Fatalf("%q leaked: audit=%s events=%s", leak, audit, events)
		}
	}
	if !strings.Contains(audit, "link-file") || !strings.Contains(audit, `"action":"check"`) {
		t.Fatalf("actions missing from the audit: %s", audit)
	}
}

func TestImportModAPI(t *testing.T) {
	e := moddedAPI(t)
	var jar bytes.Buffer
	zw := zip.NewWriter(&jar)
	w, _ := zw.Create("fabric.mod.json")
	_, _ = w.Write([]byte(`{"id":"mine","name":"Mine","version":"1.0"}`))
	_ = zw.Close()
	ctype, body := multipartBody(t, "Mine.jar", jar.Bytes())
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods/files", ctype, body); code != 201 || out != `[{"file":"Mine.jar","folder":"mods"}]` {
		t.Fatalf("import %d %s", code, out)
	}
	ctype, body = multipartBody(t, "evil.exe", jar.Bytes())
	if code, out := raw(t, e, "POST", "/api/servers/survie/mods/files", ctype, body); code != 422 || !strings.Contains(out, "mod_file_invalid") {
		t.Fatalf("bad file %d %s", code, out)
	}
}
