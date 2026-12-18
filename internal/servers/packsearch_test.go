package servers_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"warden/internal/curseforge"
	"warden/internal/servers"
)

// withCurseForge serves two modpacks: "atm10" (id 10) and "closedpack" (id 20),
// whose author forbids other tools to download it.
func withCurseForge(t *testing.T, e *env) {
	t.Helper()
	const (
		atm    = `{"id":10,"slug":"atm10","name":"All the Mods 10","classId":4471,"authors":[{"name":"ATMTeam"}],"allowModDistribution":true}`
		closed = `{"id":20,"slug":"closedpack","name":"Closed Pack","classId":4471,"allowModDistribution":false}`
		beta   = `{"id":103,"modId":10,"isAvailable":true,"displayName":"ATM10-9.0-beta","releaseType":2,"gameVersions":["26.3","NeoForge"]}`
		newest = `{"id":102,"modId":10,"isAvailable":true,"displayName":"ATM10-8.7","releaseType":1,"gameVersions":["NeoForge","Server","26.3"]}`
		gone   = `{"id":101,"modId":10,"isAvailable":false,"displayName":"ATM10-8.6","releaseType":1,"gameVersions":["26.3"]}`
		old    = `{"id":90,"modId":10,"isAvailable":true,"displayName":"ATM10-1.0","releaseType":1,"gameVersions":["26.3","NeoForge"]}`
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(s string) { _, _ = w.Write([]byte(`{"data":` + s + `}`)) }
		switch r.URL.Path {
		case "/v1/mods/search":
			switch slug := r.URL.Query().Get("slug"); slug {
			case "":
				answer(`[` + atm + `,` + closed + `]`)
			case "atm10":
				answer(`[` + atm + `]`)
			case "closedpack":
				answer(`[` + closed + `]`)
			default:
				answer(`[]`)
			}
		case "/v1/mods/10/files":
			answer(`[` + beta + `,` + newest + `,` + gone + `]`)
		case "/v1/mods/10/files/102":
			answer(newest)
		case "/v1/mods/10/files/90":
			answer(old)
		case "/v1/mods/20/files":
			answer(`[` + strings.ReplaceAll(strings.ReplaceAll(newest, `"id":102`, `"id":202`), `"modId":10`, `"modId":20`) + `]`)
		case "/v1/mods/20/files/202":
			answer(strings.ReplaceAll(newest, `"id":102`, `"id":202`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	withCFKey(t, e, "test-key")
	e.svc.CurseForgeURL = srv.URL
}

func TestSearchPacksByName(t *testing.T) {
	e := newEnv(t)
	withModrinth(t, e)
	if _, err := e.svc.SearchPacks(ctx(), "curseforge", "atm", 0); !errors.Is(err, curseforge.ErrKeyMissing) {
		t.Fatalf("no key: %v", err)
	}
	withCurseForge(t, e)
	got, err := e.svc.SearchPacks(ctx(), "modrinth", "light", 0)
	if err != nil || len(got.Hits) != 1 || got.Hits[0].Source != "modrinth" || !got.Hits[0].Distributable || got.Hits[0].ServerSide != "unsupported" {
		t.Fatalf("modrinth: %+v %v", got, err)
	}
	got, err = e.svc.SearchPacks(ctx(), "curseforge", "atm", 0)
	if err != nil || len(got.Hits) != 2 || got.Hits[0].Author != "ATMTeam" || !got.Hits[0].Distributable || got.Hits[1].Distributable {
		t.Fatalf("curseforge: %+v %v", got, err)
	}
	if _, err := e.svc.SearchPacks(ctx(), "elsewhere", "x", 0); fieldErr(t, err).Code != "pack_source_invalid" {
		t.Fatalf("source: %v", err)
	}
}

// A pasted link wins over the chosen site, and keeps the version it names.
func TestSearchPacksByLink(t *testing.T) {
	e := newEnv(t)
	withModrinth(t, e)
	withCurseForge(t, e)
	got, err := e.svc.SearchPacks(ctx(), "modrinth", " https://www.curseforge.com/minecraft/modpacks/atm10/files/90 ", 0)
	if err != nil || len(got.Hits) != 1 || got.Hits[0].Source != "curseforge" || got.Hits[0].Slug != "atm10" || got.Version != "90" {
		t.Fatalf("%+v %v", got, err)
	}
	for q, code := range map[string]string{
		"modrinth.com/modpack/nope":                              "pack_not_found",
		"https://www.curseforge.com/minecraft/modpacks/nope":     "pack_not_found",
		"https://www.curseforge.com/minecraft/mc-mods/jei":       "pack_ref_invalid",
		"https://example.com/modpack/x":                          "pack_ref_invalid",
		"https://modrinth.com/modpack/lightpack/version/2.0/zip": "pack_ref_invalid",
	} {
		if _, err := e.svc.SearchPacks(ctx(), "modrinth", q, 0); fieldErr(t, err).Code != code {
			t.Errorf("%s: %v, want %s", q, err, code)
		}
	}
	// A slash alone does not make a link.
	if got, err := e.svc.SearchPacks(ctx(), "modrinth", "light / heavy", 0); err != nil || len(got.Hits) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestPackVersionChoices(t *testing.T) {
	e := newEnv(t)
	withModrinth(t, e)
	withCurseForge(t, e)
	got, err := e.svc.PackVersions(ctx(), "modrinth", "lightpack", "")
	if err != nil || len(got) != 3 || got[0].Type != "beta" ||
		got[1] != (servers.PackVersion{ID: "vRel0002", Label: "2.0", MCVersion: "26.3", Loader: "fabric", Type: "release"}) {
		t.Fatalf("modrinth: %+v %v", got, err)
	}
	// Files taken down are left out; the file a link names is there even when old.
	got, err = e.svc.PackVersions(ctx(), "curseforge", "atm10", "90")
	if err != nil || len(got) != 3 || got[0].Type != "beta" ||
		got[1] != (servers.PackVersion{ID: "102", Label: "ATM10-8.7", MCVersion: "26.3", Loader: "neoforge", Type: "release"}) || got[2].ID != "90" {
		t.Fatalf("curseforge: %+v %v", got, err)
	}
	if _, err := e.svc.PackVersions(ctx(), "curseforge", "nope", ""); fieldErr(t, err).Code != "pack_not_found" {
		t.Fatalf("unknown: %v", err)
	}
}

// With a key, CurseForge says what the pack is: name, version and Minecraft version.
func TestCreateCurseForgePackWithKey(t *testing.T) {
	e := newEnv(t)
	withCurseForge(t, e)
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "atm10", Version: "90", MCVersion: "26.4-pre-3"}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v.MCVersion != "26.3" || v.Pack.Name != "All the Mods 10" || v.Pack.VersionLabel != "ATM10-1.0" || v.Pack.Version != "90" {
		t.Fatalf("v = %+v pack = %+v", v.Server, v.Pack)
	}
	// No version asked: the latest release, not the beta.
	in := packInput(servers.PackInput{Source: "curseforge", Ref: "atm10"})
	in.Name, in.Port = "Autre", 25566
	if v, err = e.svc.Create(ctx(), in); err != nil || v.Pack.Version != "102" {
		t.Fatalf("latest: %+v %v", v.Pack, err)
	}
	e.svc.Wait()
	for _, c := range []struct {
		in          servers.PackInput
		field, code string
	}{
		{servers.PackInput{Source: "curseforge", Ref: "nope"}, "pack.ref", "pack_not_found"},
		{servers.PackInput{Source: "curseforge", Ref: "atm10", Version: "5"}, "pack.version", "version_unknown"},
		{servers.PackInput{Source: "curseforge", Ref: "closedpack"}, "pack.upload", "pack_zip_required"},
	} {
		in := packInput(c.in)
		in.Name, in.Port = "Rien", 25567
		if _, err := e.svc.Create(ctx(), in); fieldErr(t, err) != (servers.FieldError{Field: c.field, Code: c.code}) {
			t.Errorf("%+v: %v", c.in, err)
		}
	}
}

func TestClosedPackNeedsItsZip(t *testing.T) {
	e := newEnv(t)
	withCurseForge(t, e)
	stage := func(entry string) string {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		_, _ = zw.Create(entry)
		_ = zw.Close()
		token, err := e.svc.StagePackFile(ctx(), "pack.zip", &buf)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	// The server zip, offered on the same page, has no manifest: the image cannot install it.
	in := servers.PackInput{Source: "curseforge", Ref: "closedpack", Version: "202", Upload: stage("Closed Pack/mods/a.jar")}
	if _, err := e.svc.Create(ctx(), packInput(in)); fieldErr(t, err) != (servers.FieldError{Field: "pack.upload", Code: "pack_zip_server"}) {
		t.Fatalf("server zip: %v", err)
	}
	token := stage("manifest.json")
	v, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "closedpack", Version: "202", Upload: token}))
	if err != nil || v.Pack.Name != "Closed Pack" {
		t.Fatalf("%+v %v", v.Pack, err)
	}
	e.svc.Wait()
	// The image would have to download the new version itself, which the author forbids.
	err = e.svc.ChangeVersion(ctx(), "survie", servers.VersionTarget{PackVersion: "202"})
	if fieldErr(t, err) != (servers.FieldError{Field: "packVersion", Code: "pack_not_distributable"}) {
		t.Fatalf("change: %v", err)
	}
}

func TestCurseForgeVersionChangeReadsMinecraftVersion(t *testing.T) {
	e := newEnv(t)
	withCurseForge(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "atm10", Version: "90"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	p, err := e.svc.PreviewVersion(ctx(), "survie", servers.VersionTarget{PackVersion: "102"})
	if err != nil || p.From != "ATM10-1.0" || p.To != "ATM10-8.7" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := e.svc.PreviewVersion(ctx(), "survie", servers.VersionTarget{PackVersion: "5"}); fieldErr(t, err).Code != "version_unknown" {
		t.Fatalf("unknown: %v", err)
	}
}

// Exclusions outlive a pack version change and its rollback; the start after
// each forces the image to apply them again.
func TestPackVersionChangeKeepsExclusions(t *testing.T) {
	e := newEnv(t)
	withCurseForge(t, e)
	if _, err := e.svc.Create(ctx(), packInput(servers.PackInput{Source: "curseforge", Ref: "atm10", Version: "90"})); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if _, err := e.svc.DB.Exec(`UPDATE servers SET pack = json_set(pack, '$.exclude', json('[{"projectId":"777","name":"Gone"}]')) WHERE id = 'survie'`); err != nil {
		t.Fatal(err)
	}
	kept := func(when string) {
		t.Helper()
		var exclude string
		var sync int
		if err := e.svc.DB.QueryRow(`SELECT json_extract(pack, '$.exclude[0].projectId'), pack_sync FROM servers WHERE id = 'survie'`).Scan(&exclude, &sync); err != nil {
			t.Fatal(err)
		}
		if exclude != "777" || sync == 0 {
			t.Fatalf("%s: exclude %q, pack_sync %d", when, exclude, sync)
		}
	}
	online := func() {
		e.eng.SetHealth("warden-survie", "healthy")
		e.svc.Observe(ctx(), "survie")
	}
	online()
	if err := e.svc.ChangeVersion(ctx(), "survie", servers.VersionTarget{PackVersion: "102"}); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	kept("after the change")
	if _, err := e.svc.DB.Exec(`UPDATE servers SET pack_sync = 0 WHERE id = 'survie'`); err != nil { // the start after it
		t.Fatal(err)
	}
	online()
	if err := e.svc.Rollback(ctx(), "survie"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	kept("after the rollback")
}
