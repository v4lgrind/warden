package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
			_, _ = w.Write([]byte(`{"id":"LpAcK001","slug":"lightpack","title":"Light Pack"}`))
		case "/v2/project/LpAcK001/version":
			_, _ = w.Write([]byte(`[{"id":"vRel0002","version_number":"2.0","game_versions":["26.3"],"loaders":["fabric"],"version_type":"release"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(mr.Close)
	e.svc.Modrinth = &modrinth.Client{BaseURL: mr.URL, HTTP: mr.Client(), UserAgent: "warden/test"}

	code, out := raw(t, e, "GET", "/api/modpacks/preview?source=modrinth&ref=https://modrinth.com/modpack/lightpack", "", "")
	if code != 200 || !strings.Contains(out, `"mcVersion":"26.3"`) || !strings.Contains(out, `"projectTitle":"Light Pack"`) {
		t.Fatalf("preview %d %s", code, out)
	}
	if code, out := raw(t, e, "GET", "/api/modpacks/preview?source=curseforge&ref=atm9", "", ""); code != 422 || !strings.Contains(out, "preview_unavailable") {
		t.Fatalf("cf preview %d %s", code, out)
	}
	if code, out := raw(t, e, "GET", "/api/modpacks/preview?source=modrinth&ref=nope", "", ""); code != 422 || !strings.Contains(out, "pack_not_found") {
		t.Fatalf("unknown preview %d %s", code, out)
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

	ctype, payload = multipartBody(t, "OptiFine.jar", []byte("jar"))
	if code, out := raw(t, e, "POST", "/api/servers/survie/downloads", ctype, payload); code != 204 {
		t.Fatalf("downloads %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(e.svc.DataDir, "servers", "survie", "downloads", "OptiFine.jar")); err != nil {
		t.Fatal(err)
	}
	ctype, payload = multipartBody(t, "notes.txt", []byte("x"))
	if code, out := raw(t, e, "POST", "/api/servers/survie/downloads", ctype, payload); code != 422 || !strings.Contains(out, "file_name_invalid") {
		t.Fatalf("bad name %d %s", code, out)
	}
	ctype, payload = multipartBody(t, "x.exe", []byte("x"))
	if code, out := raw(t, e, "POST", "/api/servers/packfile", ctype, payload); code != 422 || !strings.Contains(out, "pack_file_invalid") {
		t.Fatalf("bad pack file %d %s", code, out)
	}
}
