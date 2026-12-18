package servers_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/hex"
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
	"time"

	"warden/internal/curseforge"
	"warden/internal/modrinth"
	"warden/internal/servers"
)

func zipOf(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create(name)
	_, _ = w.Write([]byte(content))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// packFake is Modrinth, CurseForge and their CDN for one small pack each.
// The Modrinth pack has a server mod, a client-only mod and a shader; the
// CurseForge one has two mods, an optional file and a resource pack.
type packFake struct {
	srv        *httptest.Server
	calls      atomic.Int32  // API calls, CDN excluded
	lithiumSHA atomic.Value  // sha1 of lithium in the Modrinth pack
	subtleFP   atomic.Uint32 // fingerprint of Subtle Effects in the CurseForge pack
}

func withPackFake(t *testing.T, e *env) *packFake {
	t.Helper()
	f := &packFake{}
	f.lithiumSHA.Store("aaaa")
	f.subtleFP.Store(827183669)
	var url string
	index := func() string {
		return fmt.Sprintf(`{"formatVersion":1,"game":"minecraft","name":"Mr Pack","versionId":"1.0",
		"dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"},"files":[
		{"path":"mods/lithium-0.15.jar","hashes":{"sha1":"%[2]s"},"env":{"client":"required","server":"required"},
		 "downloads":["%[1]s/data/gvQqBUqZ/versions/lit-263/lithium-0.15.jar"]},
		{"path":"mods/zoomify-2.0.jar","hashes":{"sha1":"bbbb"},"env":{"client":"required","server":"unsupported"},
		 "downloads":["%[1]s/data/w7ThoJFB/versions/zoo-1/zoomify-2.0.jar"]},
		{"path":"shaderpacks/bsl.zip","hashes":{"sha1":"cccc"},"downloads":["%[1]s/data/Q1vvjJYV/versions/bsl-1/bsl.zip"]}]}`, url, f.lithiumSHA.Load())
	}
	const manifest = `{"minecraft":{"version":"26.3","modLoaders":[{"id":"fabric-0.20.1","primary":true}]},"manifestType":"minecraftModpack",
		"name":"Cf Pack","version":"2.0","files":[
		{"projectID":1023913,"fileID":10026576,"required":true},
		{"projectID":306612,"fileID":10034199,"required":true},
		{"projectID":555,"fileID":5550,"required":false},
		{"projectID":777,"fileID":7770,"required":true}]}`
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serve := func(b []byte) { http.ServeContent(w, r, "f", time.Time{}, bytes.NewReader(b)) }
		answer := func(s string) { _, _ = w.Write([]byte(`{"data":` + s + `}`)) }
		if r.URL.Path == "/cdn/pack.mrpack" {
			serve(zipOf(t, "modrinth.index.json", index()))
			return
		}
		if r.URL.Path == "/cdn/pack2.mrpack" {
			serve(zipOf(t, "modrinth.index.json", `{"formatVersion":1,"game":"minecraft","name":"Mr Pack","versionId":"2.0","files":[
				{"path":"mods/zoomify-2.0.jar","hashes":{"sha1":"bbbb"},"downloads":["https://cdn.modrinth.com/data/w7ThoJFB/versions/zoo-1/zoomify-2.0.jar"]}]}`))
			return
		}
		if r.URL.Path == "/cdn/pack.zip" {
			serve(zipOf(t, "manifest.json", manifest))
			return
		}
		f.calls.Add(1)
		switch r.URL.Path {
		case "/v2/project/mrpack", "/v2/project/MrPk0001":
			_, _ = w.Write([]byte(`{"id":"MrPk0001","slug":"mrpack","title":"Mr Pack","project_type":"modpack"}`))
		case "/v2/project/MrPk0001/version":
			_, _ = w.Write([]byte(`[{"id":"vMr00001","version_number":"1.0","game_versions":["26.3"],"loaders":["fabric"],"version_type":"release"}]`))
		case "/v2/version/vMr00001":
			_, _ = fmt.Fprintf(w, `{"id":"vMr00001","project_id":"MrPk0001","version_number":"1.0","version_type":"release",
				"files":[{"filename":"pack.mrpack","primary":true,"url":"%s/cdn/pack.mrpack","hashes":{"sha1":"ffff"}}]}`, url)
		case "/v2/version/vMr00002":
			_, _ = fmt.Fprintf(w, `{"id":"vMr00002","project_id":"MrPk0001","version_number":"2.0","version_type":"release",
				"files":[{"filename":"pack.mrpack","primary":true,"url":"%s/cdn/pack2.mrpack","hashes":{"sha1":"eeee"}}]}`, url)
		case "/v2/projects":
			_, _ = w.Write([]byte(`[{"id":"gvQqBUqZ","slug":"lithium","title":"Lithium","project_type":"mod"},
				{"id":"w7ThoJFB","slug":"zoomify","title":"Zoomify","project_type":"mod"}]`))
		case "/v1/mods/search":
			answer(`[{"id":30,"slug":"cfpack","name":"Cf Pack","classId":4471,"allowModDistribution":true}]`)
		case "/v1/mods/30/files/300":
			answer(`{"id":300,"modId":30,"isAvailable":true,"displayName":"Cf Pack 2.0","releaseType":1,"gameVersions":["26.3","Fabric"]}`)
		case "/v1/mods/files":
			answer(fmt.Sprintf(`[{"id":300,"modId":30,"fileName":"pack.zip","downloadUrl":"%s/cdn/pack.zip"},
				{"id":10026576,"modId":1023913,"fileName":"SubtleEffects-1.15.3.jar","fileFingerprint":%d,"downloadUrl":null},
				{"id":10034199,"modId":306612,"fileName":"fabric-api-0.92.jar","fileFingerprint":42,"downloadUrl":"x"},
				{"id":7770,"modId":777,"fileName":"faithful.zip","fileFingerprint":7}]`, url, f.subtleFP.Load()))
		case "/v1/mods":
			answer(`[{"id":1023913,"slug":"subtle-effects","name":"Subtle Effects","classId":6,"links":{"websiteUrl":"https://www.curseforge.com/minecraft/mc-mods/subtle-effects"}},
				{"id":306612,"slug":"fabric-api","name":"Fabric API","classId":6},
				{"id":777,"slug":"faithful","name":"Faithful","classId":12}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	url = f.srv.URL
	t.Cleanup(f.srv.Close)
	e.svc.Modrinth = &modrinth.Client{BaseURL: url, HTTP: f.srv.Client(), UserAgent: "warden/test"}
	e.svc.CurseForgeURL = url
	return f
}

func TestPackContentModrinth(t *testing.T) {
	e := newEnv(t)
	f := withPackFake(t, e)
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "mrpack"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got, err := e.svc.PackContent(ctx(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := []servers.PackMod{
		{ProjectID: "gvQqBUqZ", FileID: "lit-263", FileName: "lithium-0.15.jar", SHA1: "aaaa", Name: "Lithium", PageURL: "https://modrinth.com/mod/lithium"},
		{ProjectID: "w7ThoJFB", FileID: "zoo-1", FileName: "zoomify-2.0.jar", SHA1: "bbbb", Name: "Zoomify", PageURL: "https://modrinth.com/mod/zoomify", ClientOnly: true},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	// The second read comes from the cache: no API call.
	before := f.calls.Load()
	if again, err := e.svc.PackContent(ctx(), v.ID); err != nil || fmt.Sprint(again) != fmt.Sprint(want) {
		t.Fatalf("cached: %+v %v", again, err)
	}
	if n := f.calls.Load() - before; n != 0 {
		t.Fatalf("%d API calls on a cached read", n)
	}
}

func TestPackContentMrpackUpload(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	index := `{"formatVersion":1,"game":"minecraft","name":"Home","versionId":"4.2","dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"},
		"files":[{"path":"mods/lithium-0.15.jar","hashes":{"sha1":"aaaa"},"downloads":["https://cdn.modrinth.com/data/gvQqBUqZ/versions/lit-263/lithium-0.15.jar"]}]}`
	token, err := e.svc.StagePackFile(ctx(), "home.mrpack", bytes.NewReader(zipOf(t, "modrinth.index.json", index)))
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Upload: token}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got, err := e.svc.PackContent(ctx(), v.ID)
	if err != nil || len(got) != 1 || got[0].Name != "Lithium" || got[0].FileID != "lit-263" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestPackContentCurseForge(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got, err := e.svc.PackContent(ctx(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The optional file and the resource pack are not mods the image installs.
	want := []servers.PackMod{
		{ProjectID: "1023913", FileID: "10026576", FileName: "SubtleEffects-1.15.3.jar", Fingerprint: 827183669, Name: "Subtle Effects",
			PageURL: "https://www.curseforge.com/minecraft/mc-mods/subtle-effects"},
		{ProjectID: "306612", FileID: "10034199", FileName: "fabric-api-0.92.jar", Fingerprint: 42, Name: "Fabric API",
			PageURL: "https://www.curseforge.com/minecraft/mc-mods/fabric-api"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestPackContentCurseForgeWithoutKey(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300", MCVersion: "26.3"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if _, err := e.svc.PackContent(ctx(), v.ID); !errors.Is(err, curseforge.ErrKeyMissing) {
		t.Fatalf("err = %v, want ErrKeyMissing", err)
	}
}

// A CurseForge pack takes mods for its loader, not "no loader" (vanilla).
func TestPackLoaderCurseForge(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v.Pack.Loader != "fabric" {
		t.Fatalf("loader at creation = %q, want fabric", v.Pack.Loader)
	}
}

// Created without a key, the loader comes from the pack's manifest once it is read.
func TestPackLoaderCurseForgeFromManifest(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300", MCVersion: "26.3"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	withCFKey(t, e, "test-key")
	if _, err := e.svc.PackContent(ctx(), v.ID); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Get(ctx(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pack.Loader != "fabric" {
		t.Fatalf("loader = %q, want fabric", got.Pack.Loader)
	}
	if _, err := e.svc.SearchMods(ctx(), v.ID, "modrinth", "", 1); errors.Is(err, servers.ErrNotModdable) {
		t.Fatal("a modpack server is searched as vanilla")
	}
}

func TestPackContentNotAPack(t *testing.T) {
	e := newEnv(t)
	v, err := e.svc.Create(ctx(), valid())
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if got, err := e.svc.PackContent(ctx(), v.ID); err != nil || got != nil {
		t.Fatalf("got %+v %v", got, err)
	}
}

// A new pack version replaces the cached content.
func TestPackContentFollowsThePackVersion(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "mrpack"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if _, err := e.svc.PackContent(ctx(), v.ID); err != nil {
		t.Fatal(err)
	}
	// The pack moves to another version: the cache must not answer for it.
	if _, err := e.svc.DB.Exec(`UPDATE servers SET pack = json_set(pack, '$.version', 'vMr00002') WHERE id = ?`, v.ID); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.PackContent(ctx(), v.ID)
	if err != nil || len(got) != 1 || got[0].Name != "Zoomify" {
		t.Fatalf("version 2: %+v %v", got, err)
	}
}

// An uploaded CurseForge zip is read on disk; replacing the file refreshes the cache.
func TestPackContentCurseForgeUpload(t *testing.T) {
	e := newEnv(t)
	f := withPackFake(t, e)
	withCFKey(t, e, "test-key")
	manifest := func(files string) []byte {
		return zipOf(t, "manifest.json", `{"minecraft":{"version":"26.3","modLoaders":[{"id":"fabric-0.20.1","primary":true}]},"files":[`+files+`]}`)
	}
	token, err := e.svc.StagePackFile(ctx(), "pack.zip", bytes.NewReader(manifest(
		`{"projectID":1023913,"fileID":10026576,"required":true},{"projectID":306612,"fileID":10034199,"required":true}`)))
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300", Upload: token}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	got, err := e.svc.PackContent(ctx(), v.ID)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v %v", got, err)
	}
	before := f.calls.Load()
	if _, err := e.svc.PackContent(ctx(), v.ID); err != nil || f.calls.Load() != before {
		t.Fatalf("cached read: %v, %d API calls", err, f.calls.Load()-before)
	}
	path := filepath.Join(e.dataDir, "servers", v.ID, "data", v.Pack.File)
	if err := os.WriteFile(path, manifest(`{"projectID":306612,"fileID":10034199,"required":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := e.svc.PackContent(ctx(), v.ID); err != nil || len(got) != 1 || got[0].Name != "Fabric API" {
		t.Fatalf("after the file changed: %+v %v", got, err)
	}
}

// A pack without any mod is an empty list, not an unknown one.
func TestPackContentEmptyPack(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	token, err := e.svc.StagePackFile(ctx(), "pack.zip", bytes.NewReader(zipOf(t, "manifest.json", `{"files":[]}`)))
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300", Upload: token}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	for range 2 { // read, then cached
		if got, err := e.svc.PackContent(ctx(), v.ID); err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %#v %v", got, err)
		}
	}
}

// A CurseForge pack created without a key has no pinned version: the one the image installed is used.
func TestPackContentCurseForgeInstalledVersion(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", MCVersion: "26.3"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	withCFKey(t, e, "test-key")
	if got, err := e.svc.PackContent(ctx(), v.ID); err != nil || got != nil {
		t.Fatalf("before the first start: %+v %v", got, err)
	}
	data := filepath.Join(e.dataDir, "servers", v.ID, "data")
	if err := os.WriteFile(filepath.Join(data, ".curseforge-manifest.json"), []byte(`{"modId":30,"fileId":300}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := e.svc.PackContent(ctx(), v.ID); err != nil || len(got) != 2 {
		t.Fatalf("after: %+v %v", got, err)
	}
}

func packMod(t *testing.T, v servers.ModsView, name string) servers.PackModView {
	t.Helper()
	if v.Pack == nil {
		t.Fatal("no pack in the view")
	}
	for _, m := range v.Pack.Mods {
		if m.Name == name {
			return m
		}
	}
	t.Fatalf("%s not in %+v", name, v.Pack.Mods)
	return servers.PackModView{}
}

func origin(t *testing.T, v servers.ModsView, file string) string {
	t.Helper()
	for _, m := range v.Installed {
		if m.File == file {
			return m.Origin
		}
	}
	t.Fatalf("%s not installed: %+v", file, v.Installed)
	return ""
}

// A pack jar is recognised by its hash even renamed; a jar the pack does not list was added by hand.
func TestModsPackStatuses(t *testing.T) {
	e := newEnv(t)
	f := withPackFake(t, e)
	lithium := fabricJar(t, "lithium", "Lithium", "")
	sum := sha1.Sum(lithium)
	f.lithiumSHA.Store(hex.EncodeToString(sum[:]))
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "mrpack"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	putJar(t, e, "lithium-renamed.jar", lithium)
	putJar(t, e, "mine.jar", fabricJar(t, "mine", "Mine", ""))
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Lithium"); m.Status != "installed" || m.File != "lithium-renamed.jar" {
		t.Fatalf("lithium = %+v", m)
	}
	if m := packMod(t, v, "Zoomify"); m.Status != "skipped" || m.File != "" {
		t.Fatalf("zoomify = %+v", m)
	}
	if o := origin(t, v, "lithium-renamed.jar"); o != "pack" {
		t.Fatalf("lithium origin = %s", o)
	}
	if o := origin(t, v, "mine.jar"); o != "manual" {
		t.Fatalf("mine.jar origin = %s", o)
	}
}

// A file the image could not download is marked; one never tried yet is pending; the name matches too.
func TestModsPackFailedAndPending(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Fabric API"); m.Status != "pending" {
		t.Fatalf("before any start: %+v", m)
	}
	putJar(t, e, "fabric-api-0.92.jar", fabricJar(t, "fabric-api", "Fabric API", ""))
	if _, err := e.svc.DB.Exec(`UPDATE servers SET last_error = 'image:download_failed' WHERE id = 'survie'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DB.Exec(`INSERT INTO events (at, server_id, kind, details) VALUES ('2026-12-18T08:47:28Z', 'survie', 'image_failed',
		'{"code":"download_failed","subject":"Subtle Effects","files":[{"mod":"Subtle Effects","file":"SubtleEffects-1.15.3.jar","url":""}]}')`); err != nil {
		t.Fatal(err)
	}
	v, err = e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Subtle Effects"); m.Status != "failed" {
		t.Fatalf("subtle = %+v", m)
	}
	if m := packMod(t, v, "Fabric API"); m.Status != "installed" || m.File != "fabric-api-0.92.jar" {
		t.Fatalf("fabric api = %+v", m)
	}
}

// Without a CurseForge key the pack cannot be listed: every unknown jar stays with the pack.
func TestModsPackWithoutCFKey(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300", MCVersion: "26.3"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	putJar(t, e, "anything.jar", fabricJar(t, "anything", "Anything", ""))
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if v.Pack == nil || v.Pack.Unavailable != "cf_key" || len(v.Pack.Mods) != 0 {
		t.Fatalf("pack = %+v", v.Pack)
	}
	if o := origin(t, v, "anything.jar"); o != "pack" {
		t.Fatalf("origin = %s", o)
	}
}

func envOf(t *testing.T, e *env) map[string]string {
	t.Helper()
	c, ok := e.eng.Container("warden-survie")
	if !ok {
		t.Fatal("no container")
	}
	return c.Spec.Env
}

// healthyRestart restarts the server and lets Minecraft come up.
func healthyRestart(t *testing.T, e *env) map[string]string {
	t.Helper()
	if err := e.svc.Restart(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	env := envOf(t, e)
	e.eng.SetHealth("warden-survie", "healthy")
	e.svc.Observe(ctx(), "survie")
	return env
}

// Excluding a pack mod reaches the image at the next start, with one forced
// resynchronisation (the image ignores a new exclusion otherwise); putting it
// back forces one too.
func TestPackExclusionCurseForge(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if env := envOf(t, e); env["CF_EXCLUDE_MODS"] != "" || env["CF_FORCE_SYNCHRONIZE"] != "" {
		t.Fatalf("before: %v", env)
	}
	if err := e.svc.SetPackExclusion(ctx(), "survie", "1023913", true); err != nil {
		t.Fatal(err)
	}
	var pending bool
	_ = e.svc.DB.QueryRow(`SELECT recreate_pending FROM servers WHERE id = 'survie'`).Scan(&pending)
	var audits int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action = 'server.mods' AND target = 'survie'`).Scan(&audits)
	if !pending || audits != 1 {
		t.Fatalf("recreate_pending=%v audit rows=%d", pending, audits)
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Subtle Effects"); m.Status != "excluded" {
		t.Fatalf("subtle = %+v", m)
	}
	if len(v.Pack.Excluded) != 1 || v.Pack.Excluded[0].ProjectID != "1023913" || v.Pack.Excluded[0].Name != "Subtle Effects" {
		t.Fatalf("excluded = %+v", v.Pack.Excluded)
	}
	if env := healthyRestart(t, e); env["CF_EXCLUDE_MODS"] != "1023913" || env["CF_FORCE_SYNCHRONIZE"] != "true" {
		t.Fatalf("first start: %v", env)
	}
	if env := healthyRestart(t, e); env["CF_EXCLUDE_MODS"] != "1023913" || env["CF_FORCE_SYNCHRONIZE"] != "" {
		t.Fatalf("next start: %v", env)
	}
	if err := e.svc.SetPackExclusion(ctx(), "survie", "1023913", false); err != nil {
		t.Fatal(err)
	}
	if env := healthyRestart(t, e); env["CF_EXCLUDE_MODS"] != "" || env["CF_FORCE_SYNCHRONIZE"] != "true" {
		t.Fatalf("put back: %v", env)
	}
}

// Modrinth matches exclusions on file names: the pack's current one is used.
func TestPackExclusionModrinth(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "mrpack"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.SetPackExclusion(ctx(), "survie", "gvQqBUqZ", true); err != nil {
		t.Fatal(err)
	}
	if env := healthyRestart(t, e); env["MODRINTH_EXCLUDE_FILES"] != "lithium-0.15.jar" || env["MODRINTH_FORCE_SYNCHRONIZE"] != "true" {
		t.Fatalf("env: %v", env)
	}
}

func TestPackExclusionRefused(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.Create(ctx(), valid()); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.SetPackExclusion(ctx(), "survie", "123", true); fieldErr(t, err).Code != "not_a_pack" {
		t.Fatalf("not a pack: %v", err)
	}

	e = newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.SetPackExclusion(ctx(), "survie", "999", true); fieldErr(t, err).Code != "pack_mod_unknown" {
		t.Fatalf("unknown mod: %v", err)
	}
}

// Without a CurseForge key the pack cannot be listed: a slug typed by hand is accepted.
func TestPackExclusionBySlugWithoutKey(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300", MCVersion: "26.3"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	for _, bad := range []string{"", "../x", "Subtle Effects", "a,b", strings.Repeat("a", 80)} {
		if err := e.svc.SetPackExclusion(ctx(), "survie", bad, true); fieldErr(t, err).Code != "pack_mod_unknown" {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if err := e.svc.SetPackExclusion(ctx(), "survie", "subtle-effects", true); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil || v.Pack.Unavailable != "cf_key" || len(v.Pack.Excluded) != 1 || v.Pack.Excluded[0].Name != "subtle-effects" {
		t.Fatalf("pack = %+v %v", v.Pack, err)
	}
	if env := healthyRestart(t, e); env["CF_EXCLUDE_MODS"] != "subtle-effects" {
		t.Fatalf("env: %v", env)
	}
}

// The jars a pack carries in its zip belong to it, without a project to leave out.
func TestPackContentBundledJars(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"manifest.json":                       `{"files":[{"projectID":306612,"fileID":10034199,"required":true}]}`,
		"overrides/mods/Clumps-12.jar":        "jar",
		"server-overrides/mods/Clumps-12.jar": "jar", // the same jar: one line
		"overrides/config/clumps.toml":        "x",
		"overrides/mods/../evil.jar":          "jar",
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	token, err := e.svc.StagePackFile(ctx(), "pack.zip", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300", Upload: token})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	putJar(t, e, "Clumps-12.jar", fabricJar(t, "clumps", "Clumps", ""))
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Clumps-12"); !m.Bundled || m.Status != "installed" || m.ProjectID != "" {
		t.Fatalf("clumps = %+v", m)
	}
	if len(v.Pack.Mods) != 2 {
		t.Fatalf("mods = %+v", v.Pack.Mods)
	}
	if o := origin(t, v, "Clumps-12.jar"); o != "pack" {
		t.Fatalf("origin = %s", o)
	}
}

// bundledPack creates a server from an uploaded pack carrying jar in its zip.
func bundledPack(t *testing.T, e *env, source, jar string) {
	t.Helper()
	name, manifest := "pack.zip", `{"minecraft":{"version":"26.3","modLoaders":[{"id":"fabric-0.20.1"}]},
		"files":[{"projectID":306612,"fileID":10034199,"required":true}]}`
	if source == "modrinth" {
		name, manifest = "pack.mrpack", `{"formatVersion":1,"game":"minecraft","name":"Home","versionId":"1","dependencies":{"minecraft":"26.3","fabric-loader":"0.20.1"},
			"files":[{"path":"mods/lithium-0.15.jar","hashes":{"sha1":"aaaa"},"downloads":["https://cdn.modrinth.com/data/gvQqBUqZ/versions/lit-263/lithium-0.15.jar"]}]}`
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, body := range map[string]string{map[string]string{"pack.zip": "manifest.json", "pack.mrpack": "modrinth.index.json"}[name]: manifest,
		"overrides/mods/" + jar: "jar"} {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	token, err := e.svc.StagePackFile(ctx(), name, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: source, Ref: "cfpack", Version: "300", Upload: token})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	putJar(t, e, jar, fabricJar(t, "clumps", "Clumps", ""))
}

// A jar carried in the zip is left out by its file name, through the image's
// overrides exclusions, and put back the same way.
func TestPackExclusionBundledCurseForge(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	bundledPack(t, e, "curseforge", "Clumps-12.jar")
	if err := e.svc.SetPackExclusion(ctx(), "survie", "Clumps-12.jar", true); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Clumps-12"); m.Status != "excluded" {
		t.Fatalf("clumps = %+v", m)
	}
	if x := v.Pack.Excluded; len(x) != 1 || x[0].FileName != "Clumps-12.jar" || !x[0].Bundled || x[0].ProjectID != "" {
		t.Fatalf("excluded = %+v", x)
	}
	env := healthyRestart(t, e)
	if env["CF_OVERRIDES_EXCLUSIONS"] != "mods/Clumps-12.jar" || env["CF_EXCLUDE_MODS"] != "" || env["CF_FORCE_SYNCHRONIZE"] != "true" {
		t.Fatalf("env: %v", env)
	}
	if err := e.svc.SetPackExclusion(ctx(), "survie", "Clumps-12.jar", false); err != nil {
		t.Fatal(err)
	}
	if env := healthyRestart(t, e); env["CF_OVERRIDES_EXCLUSIONS"] != "" || env["CF_FORCE_SYNCHRONIZE"] != "true" {
		t.Fatalf("env after putting it back: %v", env)
	}
}

func TestPackExclusionBundledModrinth(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	const jar = "fix-1.17+,b(2)🎉.jar"
	bundledPack(t, e, "modrinth", jar)
	for _, key := range []string{jar, "gvQqBUqZ"} {
		if err := e.svc.SetPackExclusion(ctx(), "survie", key, true); err != nil {
			t.Fatal(key, err)
		}
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "fix-1.17+,b(2)🎉"); m.Status != "excluded" {
		t.Fatalf("bundled = %+v", m)
	}
	env := healthyRestart(t, e)
	// The image matches no "+" and splits on ",": each becomes "?", and the
	// emoji two (Java counts UTF-16 characters).
	if env["MODRINTH_OVERRIDES_EXCLUSIONS"] != "mods/fix-1.17??b?2???.jar" || env["MODRINTH_EXCLUDE_FILES"] != "lithium-0.15.jar" {
		t.Fatalf("env: %v", env)
	}
	if err := e.svc.SetPackExclusion(ctx(), "survie", jar, false); err != nil {
		t.Fatal(err)
	}
	if env := healthyRestart(t, e); env["MODRINTH_OVERRIDES_EXCLUSIONS"] != "" || env["MODRINTH_EXCLUDE_FILES"] != "lithium-0.15.jar" {
		t.Fatalf("env after putting it back: %v", env)
	}
}

// After an image failure, a mod absent for another reason is "missing", not "left out by the image".
func TestModsPackMissingAfterFailure(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if _, err := e.svc.DB.Exec(`UPDATE servers SET last_start_at = '2026-12-17T10:00:00Z', last_error = 'image:download_failed' WHERE id = 'survie'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DB.Exec(`INSERT INTO events (at, server_id, kind, details) VALUES ('2026-12-18T08:47:28Z', 'survie', 'image_failed',
		'{"code":"download_failed","files":[{"mod":"Subtle Effects","file":"SubtleEffects-1.15.3.jar","url":""}]}')`); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Fabric API"); m.Status != "missing" {
		t.Fatalf("fabric api = %+v", m)
	}
	if _, err := e.svc.DB.Exec(`UPDATE servers SET last_error = '' WHERE id = 'survie'`); err != nil {
		t.Fatal(err)
	}
	v, _ = e.svc.Mods(ctx(), "survie")
	if m := packMod(t, v, "Subtle Effects"); m.Status != "skipped" {
		t.Fatalf("once the failure is over: %+v", m)
	}
}

// An exclusion made while the server starts is applied at the next start: that start
// came up without the forced resynchronisation, so it must not count.
func TestPackExclusionDuringStart(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait() // started, without any exclusion
	if err := e.svc.SetPackExclusion(ctx(), "survie", "1023913", true); err != nil {
		t.Fatal(err)
	}
	e.eng.SetHealth("warden-survie", "healthy")
	e.svc.Observe(ctx(), "survie") // the start that was under way comes up
	if env := healthyRestart(t, e); env["CF_EXCLUDE_MODS"] != "1023913" || env["CF_FORCE_SYNCHRONIZE"] != "true" {
		t.Fatalf("next start: %v", env)
	}
}

// Two exclusions at once both stay.
func TestPackExclusionsAtOnce(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	withCFKey(t, e, "test-key")
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", Version: "300"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	for round := range 10 {
		excluded := round%2 == 0
		var wg sync.WaitGroup
		for _, p := range []string{"1023913", "306612"} {
			wg.Go(func() {
				if err := e.svc.SetPackExclusion(ctx(), "survie", p, excluded); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		v, err := e.svc.Mods(ctx(), "survie")
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 2, false: 0}[excluded]; len(v.Pack.Excluded) != want {
			t.Fatalf("round %d: excluded = %+v", round, v.Pack.Excluded)
		}
	}
}

// A mod put back reads « pending » until the start that brings it back, not « skipped ».
func TestPackModPutBackIsPending(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "modrinth", Ref: "mrpack"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if err := e.svc.SetPackExclusion(ctx(), "survie", "gvQqBUqZ", true); err != nil {
		t.Fatal(err)
	}
	healthyRestart(t, e) // the image removed its jar: none was ever put here
	if err := e.svc.SetPackExclusion(ctx(), "survie", "gvQqBUqZ", false); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil {
		t.Fatal(err)
	}
	if m := packMod(t, v, "Lithium"); m.Status != servers.PackPending {
		t.Fatalf("lithium = %+v", m)
	}
	healthyRestart(t, e) // the image brought nothing back: now it was left out
	if v, err = e.svc.Mods(ctx(), "survie"); err != nil || packMod(t, v, "Lithium").Status != servers.PackSkipped {
		t.Fatalf("after the start: %+v %v", packMod(t, v, "Lithium"), err)
	}
}

// A CurseForge pack without a key, whose version Warden does not know yet:
// the invitation to add a key, not « after the first start ».
func TestModsPackWithoutCFKeyNorVersion(t *testing.T) {
	e := newEnv(t)
	withPackFake(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "cfpack", MCVersion: "26.3"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	v, err := e.svc.Mods(ctx(), "survie")
	if err != nil || v.Pack == nil || v.Pack.Unavailable != "cf_key" {
		t.Fatalf("pack = %+v %v", v.Pack, err)
	}
}
