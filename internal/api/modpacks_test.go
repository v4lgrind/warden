package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"warden/internal/modrinth"
)

func multipartBody(t *testing.T, name string, content []byte) (string, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()
	return mw.FormDataContentType(), buf.String()
}

func TestCreateModpackAPI(t *testing.T) {
	e := newServersEnv(t, true)
	mr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/project/lightpack", "/v2/project/LpAcK001":
			_, _ = w.Write([]byte(`{"id":"LpAcK001","slug":"lightpack","title":"Light Pack","project_type":"modpack"}`))
		case "/v2/project/LpAcK001/version":
			_, _ = w.Write([]byte(`[{"id":"vRel0002","version_number":"2.0","game_versions":["26.3"],"loaders":["fabric"],"version_type":"release"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mr.Close)
	e.svc.Modrinth = &modrinth.Client{BaseURL: mr.URL, HTTP: mr.Client(), UserAgent: "warden/test"}

	link := "https://modrinth.com/modpack/lightpack/version/2.0"
	code, out := raw(t, e, "GET", "/api/modpacks/search?source=curseforge&q="+link, "", "")
	if code != 200 || !strings.Contains(out, `"source":"modrinth"`) || !strings.Contains(out, `"title":"Light Pack"`) || !strings.Contains(out, `"version":"2.0"`) {
		t.Fatalf("link %d %s", code, out)
	}
	if code, out := raw(t, e, "GET", "/api/modpacks/search?source=modrinth&q=https://modrinth.com/modpack/nope", "", ""); code != 422 || !strings.Contains(out, "pack_not_found") {
		t.Fatalf("unknown link %d %s", code, out)
	}
	if code, out := raw(t, e, "GET", "/api/modpacks/search?source=curseforge&q=atm", "", ""); code != 409 || !strings.Contains(out, "curseforge_key_missing") {
		t.Fatalf("no key %d %s", code, out)
	}
	code, out = raw(t, e, "GET", "/api/modpacks/versions?source=modrinth&ref=lightpack", "", "")
	if code != 200 || out != `[{"id":"vRel0002","label":"2.0","mcVersion":"26.3","loader":"fabric","type":"release"}]` {
		t.Fatalf("versions %d %s", code, out)
	}
	mr.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	if code, out := raw(t, e, "GET", "/api/modpacks/search?source=modrinth&q=other", "", ""); code != 502 || !strings.Contains(out, "modrinth_unavailable") {
		t.Fatalf("down %d %s", code, out)
	}

	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("modrinth.index.json")
	_, _ = w.Write([]byte(`{"name":"Home Pack","versionId":"4.2","dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"}}`))
	_ = zw.Close()
	ctype, payload := multipartBody(t, "home.mrpack", zbuf.Bytes())
	code, out = raw(t, e, "POST", "/api/servers/packfile", ctype, payload)
	if code != 201 {
		t.Fatalf("packfile %d %s", code, out)
	}
	var staged struct{ Token string }
	_ = json.Unmarshal([]byte(out), &staged)
	code, out = raw(t, e, "POST", "/api/servers", "application/json",
		`{"name":"Survie","type":"modpack","port":25565,"eula":true,"pack":{"source":"modrinth","upload":"`+staged.Token+`"}}`)
	if code != 202 || !strings.Contains(out, `"type":"modpack"`) || !strings.Contains(out, `"pack":{`) || !strings.Contains(out, `"name":"Home Pack"`) ||
		!strings.Contains(out, `"memoryMb":6144`) {
		t.Fatalf("create %d %s", code, out)
	}
	e.svc.Wait()
	code, out = raw(t, e, "POST", "/api/servers", "application/json",
		`{"name":"Autre","type":"modpack","port":25566,"eula":true,"pack":{"source":"curseforge","ref":"atm9"}}`)
	if code != 422 || out != `{"error":{"code":"version_unknown","field":"pack.mcVersion"}}` {
		t.Fatalf("cf without version %d %s", code, out)
	}

	ctype, payload = multipartBody(t, "x.exe", []byte("x"))
	if code, out := raw(t, e, "POST", "/api/servers/packfile", ctype, payload); code != 422 || !strings.Contains(out, "pack_file_invalid") {
		t.Fatalf("bad pack file %d %s", code, out)
	}
}
