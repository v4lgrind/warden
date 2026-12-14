package modres_test

import (
	"context"
	"encoding/json"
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
