package servers_test

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/modrinth"
	"warden/internal/servers"
)

// withModrinth serves a modpack "lightpack" whose latest release (v2) is for 26.3.
func withModrinth(t *testing.T, e *env) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/search":
			_, _ = w.Write([]byte(`{"hits":[{"slug":"lightpack","project_id":"LpAcK001","title":"Light Pack","author":"Alex","server_side":"unsupported"}]}`))
		case "/v2/project/lightpack", "/v2/project/LpAcK001":
			_, _ = w.Write([]byte(`{"id":"LpAcK001","slug":"lightpack","title":"Light Pack","project_type":"modpack"}`))
		case "/v2/project/LpAcK001/version":
			_, _ = w.Write([]byte(`[
				{"id":"vBeta003","version_number":"3.0-beta","game_versions":["26.4-pre-3"],"loaders":["fabric"],"version_type":"beta"},
				{"id":"vRel0002","version_number":"2.0","game_versions":["26.3"],"loaders":["fabric"],"version_type":"release"},
				{"id":"vRel0001","version_number":"1.0","game_versions":["26.3"],"loaders":["fabric"],"version_type":"release"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	e.svc.Modrinth = &modrinth.Client{BaseURL: srv.URL, HTTP: srv.Client(), UserAgent: "warden/test"}
}

func packInput(p servers.PackInput) servers.CreateInput {
	in := valid()
	in.Type, in.Version, in.MemoryMB, in.Pack = "modpack", "", 0, &p
	return in
}

// The downloads folder is made through Warden's own path; Docker gets the host one.
func TestCreatePackWithHostPaths(t *testing.T) {
	e := newEnv(t)
	withModrinth(t, e)
	e.svc.HostDataDir = "/nonexistent-host/warden"
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "https://modrinth.com/modpack/lightpack"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, ok := e.eng.Container("warden-survie")
	if !ok {
		got, _ := e.svc.Get(ctx(), v.ID)
		t.Fatalf("container not created: %+v", got)
	}
	if c.Spec.DownloadsDir != "/nonexistent-host/warden/servers/survie/downloads" {
		t.Fatalf("downloads = %q", c.Spec.DownloadsDir)
	}
	if _, err := os.Stat(filepath.Join(e.dataDir, "servers", "survie", "downloads")); err != nil {
		t.Fatalf("downloads folder not made: %v", err)
	}
}

func packJSON(t *testing.T, e *env, id string) string {
	t.Helper()
	var raw string
	_ = e.svc.DB.QueryRow(`SELECT COALESCE(pack, '') FROM servers WHERE id = ?`, id).Scan(&raw)
	return raw
}

func TestCreateModrinthPack(t *testing.T) {
	e := newEnv(t)
	withModrinth(t, e)
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "https://modrinth.com/modpack/lightpack"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v.Type != "modpack" || v.MCVersion != "26.3" || v.MemoryMB != 6144 {
		t.Fatalf("v = %+v", v.Server)
	}
	c, _ := e.eng.Container("warden-survie")
	env := c.Spec.Env
	if env["TYPE"] != "MODRINTH" || env["MODRINTH_MODPACK"] != "lightpack" || env["MODRINTH_VERSION"] != "vRel0002" {
		t.Fatalf("env = %v", env)
	}
	if _, set := env["VERSION"]; set {
		t.Fatalf("VERSION set: %v", env)
	}
	if !strings.HasSuffix(c.Spec.Image, ":java25") || c.Spec.DownloadsDir != filepath.Join(e.dataDir, "servers", "survie", "downloads") {
		t.Fatalf("image=%s downloads=%s", c.Spec.Image, c.Spec.DownloadsDir)
	}
	raw := packJSON(t, e, "survie")
	for _, want := range []string{`"source":"modrinth"`, `"ref":"lightpack"`, `"version":"vRel0002"`, `"name":"Light Pack"`, `"versionLabel":"2.0"`, `"loader":"fabric"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("pack = %s, missing %s", raw, want)
		}
	}
	if v.Pack == nil || v.Pack.Name != "Light Pack" {
		t.Fatalf("view pack = %+v", v.Pack)
	}
	// A pinned version is honoured.
	in := packInput(servers.PackInput{Source: "modrinth", Ref: "lightpack", Version: "1.0"})
	in.Name, in.Port = "Autre", 25566
	if _, err := e.svc.Create(ctx(), in); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ = e.eng.Container("warden-autre")
	if c.Spec.Env["MODRINTH_VERSION"] != "vRel0001" {
		t.Fatalf("pinned env = %v", c.Spec.Env)
	}
	// Unknown pack: a field error.
	in = packInput(servers.PackInput{Source: "modrinth", Ref: "nope"})
	in.Name, in.Port = "Rien", 25567
	if _, err := e.svc.Create(ctx(), in); fieldErr(t, err) != (servers.FieldError{Field: "pack.ref", Code: "pack_not_found"}) {
		t.Fatalf("err = %v", err)
	}
}

func mrpack(t *testing.T, index string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("modrinth.index.json")
	_, _ = w.Write([]byte(index))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCreateMrpackUpload(t *testing.T) {
	e := newEnv(t)
	token, err := e.svc.StagePackFile(ctx(), "my pack.mrpack", bytes.NewReader(mrpack(t,
		`{"formatVersion":1,"game":"minecraft","name":"Home Pack","versionId":"4.2","dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"}}`)))
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Upload: token}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v.MCVersion != "26.3" || v.Pack == nil || v.Pack.Name != "Home Pack" || v.Pack.VersionLabel != "4.2" || v.Pack.Loader != "fabric" {
		t.Fatalf("v = %+v pack = %+v", v.Server, v.Pack)
	}
	c, _ := e.eng.Container("warden-survie")
	if c.Spec.Env["MODRINTH_MODPACK"] != "/data/.warden/pack.mrpack" || c.Spec.Env["MODRINTH_VERSION"] != "" {
		t.Fatalf("env = %v", c.Spec.Env)
	}
	if _, err := os.Stat(filepath.Join(e.dataDir, "servers", "survie", "data", ".warden", "pack.mrpack")); err != nil {
		t.Fatal(err)
	}
	// The staged file was moved, and a token cannot be reused or forged.
	in := packInput(servers.PackInput{Source: "modrinth", Upload: token})
	in.Name, in.Port = "Autre", 25566
	if _, err := e.svc.Create(ctx(), in); fieldErr(t, err).Field != "pack.upload" {
		t.Fatalf("reused token: %v", err)
	}
	in.Pack.Upload = "../../warden.db"
	if _, err := e.svc.Create(ctx(), in); fieldErr(t, err).Field != "pack.upload" {
		t.Fatalf("forged token: %v", err)
	}
	if _, err := e.svc.StagePackFile(ctx(), "evil.exe", strings.NewReader("x")); fieldErr(t, err).Code != "pack_file_invalid" {
		t.Fatalf("bad extension: %v", err)
	}
}

func TestCreateCurseForgePackNeedsMCVersion(t *testing.T) {
	e := newEnv(t)
	_, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "https://www.curseforge.com/minecraft/modpacks/all-the-mods-9"}))
	if fe := fieldErr(t, err); fe.Field != "pack.mcVersion" || fe.Code != "version_unknown" {
		t.Fatalf("err = %v", err)
	}
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "all-the-mods-9", Version: "5555555", MCVersion: "26.3"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	c, _ := e.eng.Container("warden-survie")
	env := c.Spec.Env
	if env["TYPE"] != "AUTO_CURSEFORGE" || env["CF_SLUG"] != "all-the-mods-9" || env["CF_FILE_ID"] != "5555555" || v.Pack.Name != "all-the-mods-9" {
		t.Fatalf("env = %v pack = %+v", env, v.Pack)
	}
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge"})); fieldErr(t, err).Field != "pack.ref" {
		t.Fatalf("no ref: %v", err)
	}
}

func TestPackServerMCVersionLearnedFromLog(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "atm", MCVersion: "26.3"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	logs := filepath.Join(e.dataDir, "servers", "survie", "data", "logs")
	_ = os.MkdirAll(logs, 0o755)
	_ = os.WriteFile(filepath.Join(logs, "latest.log"), []byte("[10:00:00] [main/INFO]: Loading\n[10:00:01] [Server thread/INFO]: Starting minecraft server version 26.4-pre-3\n"), 0o644)
	e.eng.SetHealth("warden-survie", "healthy")
	e.svc.Observe(ctx(), "survie")
	if v := e.state(t, "survie"); v.MCVersion != "26.4-pre-3" {
		t.Fatalf("mcVersion = %q", v.MCVersion)
	}
}

// The image reads files to download by hand from /downloads.
func TestDownloadsDirMountedForPacks(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "atm", MCVersion: "26.3"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	dir := filepath.Join(e.dataDir, "servers", "survie", "downloads")
	if c, _ := e.eng.Container("warden-survie"); c.Spec.DownloadsDir != dir {
		t.Fatalf("downloads = %q", c.Spec.DownloadsDir)
	}
	// Created by Warden, so it belongs to Warden's user and not to root.
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Fatalf("downloads dir: %v", err)
	}
	// Non-modpack servers get no /downloads mount.
	e2 := newEnv(t)
	running(t, e2)
	if c, _ := e2.eng.Container("warden-survie"); c.Spec.DownloadsDir != "" {
		t.Fatalf("vanilla downloads = %q", c.Spec.DownloadsDir)
	}
}

// A pack sent but never used to create a server is purged after a day.
func TestStagedPacksExpire(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.dataDir, "uploads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old, recent := filepath.Join(dir, "0123456789abcdef0123456789abcdef.mrpack"), filepath.Join(dir, "fedcba9876543210fedcba9876543210.zip")
	for _, f := range []string{old, recent} {
		if err := os.WriteFile(f, []byte("pack"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	leftover := filepath.Join(dir, "import-123")
	if err := os.MkdirAll(leftover, 0o700); err != nil {
		t.Fatal(err)
	}
	twoDays := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(old, twoDays, twoDays)
	_ = os.Chtimes(leftover, twoDays, twoDays)
	if _, err := e.svc.StagePackFile(ctx(), "new.mrpack", strings.NewReader("x")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old upload kept: %v", err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("recent upload removed: %v", err)
	}
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("old import folder kept: %v", err)
	}
}

// A CurseForge file id is a number: anything else never reaches CF_FILE_ID.
func TestCurseForgeFileIdMustBeANumber(t *testing.T) {
	e := newEnv(t)
	for _, bad := range []string{"abc", "12 34", "1;rm", "-5"} {
		_, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "atm", Version: bad, MCVersion: "26.3"}))
		if fe := fieldErr(t, err); fe.Field != "pack.version" || fe.Code != "version_unknown" {
			t.Errorf("create %q: %+v", bad, fe)
		}
	}
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "atm", MCVersion: "26.3"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	err := e.svc.ChangeVersion(ctx(), "survie", servers.VersionTarget{PackVersion: "next", MCVersion: "26.3"})
	if fe := fieldErr(t, err); fe.Field != "packVersion" || fe.Code != "version_unknown" {
		t.Fatalf("change: %+v", fe)
	}
}

// A link planted in the data folder never sends the pack outside it.
func TestPackUploadStaysInsideTheDataFolder(t *testing.T) {
	e := newEnv(t)
	outside := t.TempDir()
	data := filepath.Join(e.dataDir, "servers", "survie", "data")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(data, ".warden")); err != nil {
		t.Fatal(err)
	}
	token, err := e.svc.StagePackFile(ctx(), "my pack.mrpack", bytes.NewReader(mrpack(t,
		`{"formatVersion":1,"game":"minecraft","name":"Home Pack","versionId":"4.2","dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"}}`)))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Upload: token}))
	e.svc.Wait()
	if list, _ := os.ReadDir(outside); len(list) != 0 {
		t.Fatalf("written outside: %v", list)
	}
}
