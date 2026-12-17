package modrinth_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"warden/internal/modrinth"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type fakeModrinth struct {
	srv   *httptest.Server
	last  atomic.Pointer[http.Request]
	calls atomic.Int32
	body  atomic.Pointer[[]byte]
}

func newFake(t *testing.T) (*fakeModrinth, *modrinth.Client) {
	t.Helper()
	f := &fakeModrinth{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.last.Store(r)
		f.calls.Add(1)
		switch r.URL.Path {
		case "/v2/search":
			_, _ = w.Write(fixture(t, "search_sodium.json"))
		case "/v2/project/cobblemon-fabric", "/v2/project/5FFgwNNP":
			_, _ = w.Write(fixture(t, "project_cobblemon.json"))
		case "/v2/project/5FFgwNNP/version", "/v2/project/cobblemon-fabric/version":
			_, _ = w.Write(fixture(t, "versions_cobblemon.json"))
		case "/v2/project/a-mod":
			_, _ = w.Write([]byte(`{"id":"AmOd0001","slug":"a-mod","title":"A mod","project_type":"mod"}`))
		case "/v2/project/sodium/version":
			_, _ = w.Write(fixture(t, "versions_sodium.json"))
		case "/v2/version/WpLMZKBh":
			_, _ = w.Write(fixture(t, "version_sodium.json"))
		case "/v2/version_files":
			b, _ := io.ReadAll(r.Body)
			f.body.Store(&b)
			_, _ = w.Write(fixture(t, "version_files.json"))
		case "/v2/projects":
			_, _ = w.Write(fixture(t, "projects.json"))
		case "/v2/project/busy/version":
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f, &modrinth.Client{BaseURL: f.srv.URL, HTTP: f.srv.Client(), UserAgent: "warden/1.2.3"}
}

func facets(t *testing.T, r *http.Request) [][]string {
	t.Helper()
	var out [][]string
	if err := json.Unmarshal([]byte(r.URL.Query().Get("facets")), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSearchFacetsAndClientOnlyFiltered(t *testing.T) {
	f, c := newFake(t)
	hits, err := c.Search(context.Background(), "sodium", "fabric", "26.3", "mod", 10)
	if err != nil {
		t.Fatal(err)
	}
	r := f.last.Load()
	if r.URL.Query().Get("query") != "sodium" || r.URL.Query().Get("limit") != "10" {
		t.Fatalf("query = %v", r.URL.RawQuery)
	}
	want := [][]string{{"categories:fabric"}, {"versions:26.3"}, {"project_type:mod"}}
	if got := facets(t, r); !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("facets = %v", got)
	}
	// sodium, sodium-extra, reeses-sodium-options are client-only on Modrinth.
	if len(hits) != 1 || hits[0].Slug != "sodium-shadowy-path-blocks" || hits[0].Title == "" || hits[0].ProjectID == "" ||
		hits[0].Author == "" || hits[0].Downloads == 0 || !strings.HasPrefix(hits[0].IconURL, "https://") {
		t.Fatalf("hits = %+v", hits)
	}
	// Cached: the same search does not hit Modrinth again.
	n := f.calls.Load()
	_, _ = c.Search(context.Background(), "sodium", "fabric", "26.3", "mod", 10)
	if f.calls.Load() != n {
		t.Fatal("search not cached")
	}
}

func TestSearchPaperUsesPluginLoaders(t *testing.T) {
	f, c := newFake(t)
	if _, err := c.Search(context.Background(), "", "paper", "26.3", "plugin", 5); err != nil {
		t.Fatal(err)
	}
	got := facets(t, f.last.Load())
	want := [][]string{{"categories:paper", "categories:spigot", "categories:bukkit", "categories:purpur"}, {"versions:26.3"}, {"project_type:plugin"}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("facets = %v", got)
	}
}

func TestPackVersionLatestAndPinned(t *testing.T) {
	_, c := newFake(t)
	pv, err := c.PackVersion(context.Background(), "cobblemon-fabric", "")
	want := modrinth.PackVersion{ProjectSlug: "cobblemon-fabric", ProjectTitle: "Cobblemon Modpack [Fabric]", VersionID: "YQpPe5Iu",
		VersionNumber: "1.8.4", MCVersion: "1.21.1", Loader: "fabric"}
	if err != nil || pv.ProjectSlug != want.ProjectSlug || pv.VersionID != want.VersionID || pv.VersionNumber != want.VersionNumber ||
		pv.MCVersion != want.MCVersion || pv.Loader != want.Loader || pv.ProjectTitle == "" {
		t.Fatalf("latest = %+v, %v", pv, err)
	}
	for _, v := range []string{"y1Dq3GgQ", "1.8.3"} {
		pv, err := c.PackVersion(context.Background(), "5FFgwNNP", v)
		if err != nil || pv.VersionID != "y1Dq3GgQ" || pv.VersionNumber != "1.8.3" {
			t.Fatalf("pinned %s = %+v, %v", v, pv, err)
		}
	}
	if _, err := c.PackVersion(context.Background(), "cobblemon-fabric", "9.9.9"); !errors.Is(err, modrinth.ErrNotFound) {
		t.Fatalf("unknown version: %v", err)
	}
	if _, err := c.PackVersion(context.Background(), "nope", ""); !errors.Is(err, modrinth.ErrNotFound) {
		t.Fatalf("unknown pack: %v", err)
	}
}

func TestModrinthDownIsAClearError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	c := &modrinth.Client{BaseURL: srv.URL, HTTP: srv.Client(), UserAgent: "warden/1"}
	if _, err := c.Search(context.Background(), "x", "fabric", "26.3", "mod", 5); !errors.Is(err, modrinth.ErrUnavailable) {
		t.Fatalf("5xx: %v", err)
	}
	srv.Close()
	if _, err := c.PackVersion(context.Background(), "x", ""); !errors.Is(err, modrinth.ErrUnavailable) {
		t.Fatalf("down: %v", err)
	}
	huge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"hits":[` + strings.Repeat(" ", 5<<20) + `]}`))
	}))
	t.Cleanup(huge.Close)
	c = &modrinth.Client{BaseURL: huge.URL, HTTP: huge.Client(), UserAgent: "warden/1"}
	if _, err := c.Search(context.Background(), "x", "fabric", "26.3", "mod", 5); !errors.Is(err, modrinth.ErrUnavailable) {
		t.Fatalf("oversized: %v", err)
	}
}

func TestUserAgentIsGeneric(t *testing.T) {
	f, c := newFake(t)
	_, _ = c.Search(context.Background(), "a", "fabric", "26.3", "mod", 5)
	r := f.last.Load()
	if ua := r.Header.Get("User-Agent"); ua != "warden/1.2.3" {
		t.Fatalf("User-Agent = %q", ua)
	}
	if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
		t.Fatalf("headers = %v", r.Header)
	}
}

// A pack with many versions stays under the body cap: changelogs are not asked for.
func TestPackVersionSkipsChangelogs(t *testing.T) {
	f, c := newFake(t)
	if _, err := c.PackVersion(context.Background(), "cobblemon-fabric", ""); err != nil {
		t.Fatal(err)
	}
	if r := f.last.Load(); r.URL.Path != "/v2/project/5FFgwNNP/version" || r.URL.Query().Get("include_changelog") != "false" {
		t.Fatalf("last request = %s?%s", r.URL.Path, r.URL.RawQuery)
	}
}

func TestVersionsQuery(t *testing.T) {
	f, c := newFake(t)
	vs, err := c.Versions(context.Background(), "sodium", "fabric", "26.3")
	if err != nil {
		t.Fatal(err)
	}
	q := f.last.Load().URL.Query()
	if q.Get("loaders") != `["fabric"]` || q.Get("game_versions") != `["26.3"]` {
		t.Fatalf("query = %v", q)
	}
	if len(vs) != 3 || vs[0].ID != "WpLMZKBh" || vs[0].ProjectID != "AANobbMI" || vs[0].Type != "release" || vs[1].Type != "beta" ||
		vs[0].Number != "mc26.3-0.9.4-fabric" || vs[0].Date.IsZero() || !slices.Contains(vs[0].GameVersions, "26.3") || !slices.Contains(vs[0].Loaders, "fabric") {
		t.Fatalf("versions = %+v", vs)
	}
}

func TestVersionPrimaryFile(t *testing.T) {
	_, c := newFake(t)
	v, err := c.Version(context.Background(), "WpLMZKBh")
	if err != nil {
		t.Fatal(err)
	}
	if v.FileName != "sodium-fabric-0.9.4+mc26.3.jar" || v.SHA1 != "861d8a780378d6b4ee7aa0ec4b15a41ae8ef9d72" {
		t.Fatalf("file = %q %q (the primary file, not the first)", v.FileName, v.SHA1)
	}
}

func TestRequiredDepsOnly(t *testing.T) {
	_, c := newFake(t)
	v, err := c.Version(context.Background(), "WpLMZKBh")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.RequiredDeps) != 1 || v.RequiredDeps[0].ProjectID != "P7dR8mSH" || v.RequiredDeps[0].VersionID != "" {
		t.Fatalf("deps = %+v", v.RequiredDeps)
	}
}

func TestByHashes(t *testing.T) {
	f, c := newFake(t)
	got, err := c.ByHashes(context.Background(), []string{"861d8a780378d6b4ee7aa0ec4b15a41ae8ef9d72", "1111111111111111111111111111111111111111"})
	if err != nil {
		t.Fatal(err)
	}
	var sent struct {
		Hashes    []string
		Algorithm string
	}
	_ = json.Unmarshal(*f.body.Load(), &sent)
	if f.last.Load().Method != http.MethodPost || sent.Algorithm != "sha1" || len(sent.Hashes) != 2 {
		t.Fatalf("request = %s", *f.body.Load())
	}
	if len(got) != 1 || got["861d8a780378d6b4ee7aa0ec4b15a41ae8ef9d72"].ProjectID != "AANobbMI" {
		t.Fatalf("got = %+v", got)
	}
}

func TestProjects(t *testing.T) {
	f, c := newFake(t)
	ps, err := c.Projects(context.Background(), []string{"AANobbMI", "P7dR8mSH"})
	if err != nil {
		t.Fatal(err)
	}
	if q := f.last.Load().URL.Query().Get("ids"); q != `["AANobbMI","P7dR8mSH"]` {
		t.Fatalf("ids = %q", q)
	}
	if len(ps) != 2 || ps[1].Slug != "fabric-api" || ps[0].PageURL != "https://modrinth.com/mod/sodium" {
		t.Fatalf("projects = %+v", ps)
	}
}

func TestUnavailableOn429(t *testing.T) {
	_, c := newFake(t)
	if _, err := c.Versions(context.Background(), "busy", "fabric", "26.3"); !errors.Is(err, modrinth.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestSearchPacksKeepsClientOnly(t *testing.T) {
	f, c := newFake(t)
	hits, err := c.SearchPacks(context.Background(), "sodium", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := facets(t, f.last.Load()); !slices.EqualFunc(got, [][]string{{"project_type:modpack"}}, slices.Equal) {
		t.Fatalf("facets = %v", got)
	}
	if !slices.ContainsFunc(hits, func(h modrinth.Hit) bool { return h.ServerSide == "unsupported" }) {
		t.Fatalf("client-only packs hidden: %+v", hits)
	}
}

func TestPackByLink(t *testing.T) {
	_, c := newFake(t)
	h, err := c.Pack(context.Background(), "cobblemon-fabric")
	if err != nil || h.Slug != "cobblemon-fabric" || h.ProjectID != "5FFgwNNP" || h.ServerSide != "required" || h.IconURL == "" {
		t.Fatalf("%+v %v", h, err)
	}
	for _, ref := range []string{"nope", "a-mod"} { // "a-mod" exists, but is not a modpack
		if _, err := c.Pack(context.Background(), ref); !errors.Is(err, modrinth.ErrNotFound) {
			t.Errorf("%s: %v", ref, err)
		}
	}
}

func TestPackVersionsList(t *testing.T) {
	_, c := newFake(t)
	vs, err := c.PackVersions(context.Background(), "cobblemon-fabric")
	if err != nil || len(vs) != 3 {
		t.Fatalf("%+v %v", vs, err)
	}
	want := modrinth.PackVersion{ProjectSlug: "cobblemon-fabric", ProjectTitle: "Cobblemon Official Modpack [Fabric]",
		VersionID: "YQpPe5Iu", VersionNumber: "1.8.4", MCVersion: "1.21.1", Loader: "fabric", Type: "release"}
	if vs[0] != want {
		t.Fatalf("%+v", vs[0])
	}
}
