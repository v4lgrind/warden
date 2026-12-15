package modres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"warden/internal/curseforge"
	"warden/internal/modres"
	"warden/internal/modrinth"
)

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSourcesMapClients(t *testing.T) {
	var files struct{ Data []json.RawMessage }
	_ = json.Unmarshal(read(t, "../curseforge/testdata/files.json"), &files)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/project/sodium/version":
			_, _ = w.Write(read(t, "../modrinth/testdata/versions_sodium.json"))
		case "/v2/version/WpLMZKBh":
			_, _ = w.Write(read(t, "../modrinth/testdata/version_sodium.json"))
		case "/v2/projects":
			_, _ = w.Write(read(t, "../modrinth/testdata/projects.json"))
		case "/v1/mods/245755":
			_, _ = w.Write([]byte(`{"data":{"id":245755,"slug":"waystones","name":"Waystones","classId":6,"allowModDistribution":true,
				"links":{"websiteUrl":"https://www.curseforge.com/minecraft/mc-mods/waystones"}}}`))
		case "/v1/mods/245755/files":
			_, _ = w.Write(read(t, "../curseforge/testdata/files.json"))
		case "/v1/mods/245755/files/10031505":
			_, _ = w.Write(append(append([]byte(`{"data":`), files.Data[0]...), '}'))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	mr := modres.NewModrinthSource(&modrinth.Client{BaseURL: srv.URL, HTTP: srv.Client(), UserAgent: "warden/test"})
	cands, err := mr.Candidates(ctx, "sodium", "fabric", "26.3")
	if err != nil || len(cands) != 3 {
		t.Fatalf("modrinth candidates = %d, %v", len(cands), err)
	}
	c := cands[0]
	if c.Source != "modrinth" || c.ProjectID != "AANobbMI" || c.Slug != "sodium" || c.Title == "" || c.VersionID != "WpLMZKBh" ||
		c.Type != "release" || c.FileName == "" || c.Date.IsZero() || !slices.Equal(c.Deps, []string{"P7dR8mSH"}) || !c.Distributable ||
		c.PageURL != "https://modrinth.com/mod/sodium" {
		t.Fatalf("modrinth candidate = %+v", c)
	}
	if ex, err := mr.Exact(ctx, "AANobbMI", "WpLMZKBh"); err != nil || ex.VersionID != "WpLMZKBh" || ex.Slug != "sodium" {
		t.Fatalf("modrinth exact = %+v, %v", ex, err)
	}
	// A link may name the version by its number instead of its id.
	if ex, err := mr.Exact(ctx, "sodium", "mc26.3-0.9.4-fabric"); err != nil || ex.VersionID != "WpLMZKBh" {
		t.Fatalf("modrinth exact by number = %+v, %v", ex, err)
	}
	if id, err := mr.Identify(ctx, "P7dR8mSH"); err != nil || id.Slug != "fabric-api" || id.ProjectID != "P7dR8mSH" {
		t.Fatalf("modrinth identify = %+v, %v", id, err)
	}

	cf := modres.NewCurseForgeSource(&curseforge.Client{BaseURL: srv.URL, Key: "k"})
	cands, err = cf.Candidates(ctx, "245755", "fabric", "26.3")
	if err != nil || len(cands) != 3 {
		t.Fatalf("curseforge candidates = %d, %v", len(cands), err)
	}
	c = cands[0]
	if c.Source != "curseforge" || c.ProjectID != "245755" || c.Slug != "waystones" || c.VersionID != "10031505" || c.Type != "release" ||
		c.FileName != "waystones-fabric-26.3-26.3.0.4.jar" || len(c.Deps) != 3 || !c.Distributable || c.Label == "" ||
		c.PageURL != "https://www.curseforge.com/minecraft/mc-mods/waystones" {
		t.Fatalf("curseforge candidate = %+v", c)
	}
	if ex, err := cf.Exact(ctx, "245755", "10031505"); err != nil || ex.VersionID != "10031505" || ex.Slug != "waystones" {
		t.Fatalf("curseforge exact = %+v, %v", ex, err)
	}
}

// "clumps" names a Fabric mod and a Bukkit plugin on CurseForge: a Fabric
// server gets the mod, a Paper server the plugin, and a pasted file link the
// project the file belongs to.
func TestCurseForgeSlugSharedByAModAndAPlugin(t *testing.T) {
	file := func(id, mod int64, name string) string {
		return fmt.Sprintf(`{"id":%d,"modId":%d,"fileName":%q,"displayName":%q,"releaseType":1,"isAvailable":true,
			"fileDate":"2026-12-01T00:00:00Z","dependencies":[]}`, id, mod, name, name)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/mods/search":
			_, _ = w.Write([]byte(`{"data":[{"id":1133055,"slug":"clumps","classId":5,"name":"Clumps Plugin","allowModDistribution":true},` +
				`{"id":256717,"slug":"clumps","classId":6,"name":"Clumps","allowModDistribution":true}]}`))
		case "/v1/mods/256717/files":
			_, _ = w.Write([]byte(`{"data":[` + file(8897016, 256717, "Clumps-fabric-26.3-26.3.2.jar") + `]}`))
		case "/v1/mods/1133055/files":
			_, _ = w.Write([]byte(`{"data":[` + file(7000001, 1133055, "ClumpsPlugin-1.2.jar") + `]}`))
		case "/v1/mods/1133055/files/7000001":
			_, _ = w.Write([]byte(`{"data":` + file(7000001, 1133055, "ClumpsPlugin-1.2.jar") + `}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()
	cf := modres.NewCurseForgeSource(&curseforge.Client{BaseURL: srv.URL, Key: "k"})

	if cands, err := cf.Candidates(ctx, "clumps", "fabric", "26.3"); err != nil || len(cands) != 1 || cands[0].ProjectID != "256717" {
		t.Fatalf("fabric = %+v, %v (want the mod)", cands, err)
	}
	if cands, err := cf.Candidates(ctx, "clumps", "paper", "26.3"); err != nil || len(cands) != 1 || cands[0].ProjectID != "1133055" {
		t.Fatalf("paper = %+v, %v (want the plugin)", cands, err)
	}
	if ex, err := cf.Exact(ctx, "clumps", "7000001"); err != nil || ex.ProjectID != "1133055" || ex.FileName != "ClumpsPlugin-1.2.jar" {
		t.Fatalf("exact = %+v, %v (want the plugin's file)", ex, err)
	}
}
