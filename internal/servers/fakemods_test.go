package servers_test

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"warden/internal/modrinth"
)

// fakeVersion is one Modrinth version in the fake catalog.
type fakeVersion struct {
	ID, Number, Type string
	Age              int // days before 2026-12-01
	Games, Loaders   []string
	Deps             []string // required project ids
}

type fakeProject struct {
	ID, Slug, Title string
	Versions        []fakeVersion // newest first
}

// modCatalog is a fake Modrinth with a few projects. A project whose id or
// slug is in down answers 400 (unreachable).
type modCatalog struct {
	srv      *httptest.Server
	projects []fakeProject
	down     atomic.Pointer[[]string]
	calls    atomic.Int32
	mu       sync.Mutex
	hashes   map[string]string        // sha1 → version id
	held     map[string]chan struct{} // slug → closed to answer
}

var bothMC = []string{"26.2", "26.3"}

func defaultCatalog() []fakeProject {
	fab := []string{"fabric"}
	return []fakeProject{
		{ID: "AANobbMI", Slug: "sodium", Title: "Sodium", Versions: []fakeVersion{
			{ID: "sod-b1", Number: "0.10.0-beta.2", Type: "beta", Age: -1, Games: []string{"26.3"}, Loaders: fab},
			{ID: "sod-263", Number: "0.9.4", Type: "release", Age: 0, Games: []string{"26.3"}, Loaders: fab},
			{ID: "sod-b0", Number: "0.10.0-beta.1", Type: "beta", Age: 5, Games: []string{"26.3"}, Loaders: fab},
			{ID: "sod-262", Number: "0.9.1", Type: "release", Age: 30, Games: []string{"26.2"}, Loaders: fab}}},
		{ID: "gvQqBUqZ", Slug: "lithium", Title: "Lithium", Versions: []fakeVersion{
			{ID: "lit-263", Number: "0.15.2", Type: "release", Age: 0, Games: []string{"26.3"}, Loaders: fab},
			{ID: "lit-262", Number: "0.15.0", Type: "release", Age: 30, Games: []string{"26.2"}, Loaders: fab},
			{ID: "AbCd1234", Number: "0.14.0", Type: "release", Age: 90, Games: []string{"26.2"}, Loaders: fab}}},
		{ID: "fALzjamp", Slug: "chunky", Title: "Chunky", Versions: []fakeVersion{
			{ID: "chk-263", Number: "1.5.0", Type: "release", Age: 0, Games: bothMC, Loaders: []string{"fabric", "paper"}}}},
		{ID: "P7dR8mSH", Slug: "fabric-api", Title: "Fabric API", Versions: []fakeVersion{
			{ID: "fapi-263", Number: "0.140.0", Type: "release", Age: 0, Games: []string{"26.3"}, Loaders: fab},
			{ID: "fapi-262", Number: "0.130.0", Type: "release", Age: 30, Games: []string{"26.2"}, Loaders: fab}}},
		{ID: "BALM0001", Slug: "balm", Title: "Balm", Versions: []fakeVersion{
			{ID: "balm-new", Number: "26.3.0.3", Type: "release", Age: 1, Games: bothMC, Loaders: fab},
			{ID: "balm-old", Number: "26.3.0.1", Type: "release", Age: 20, Games: bothMC, Loaders: fab}}},
		{ID: "WAYS0001", Slug: "waystones", Title: "Waystones", Versions: []fakeVersion{
			{ID: "ways-new", Number: "26.3.0.4", Type: "release", Age: 2, Games: bothMC, Loaders: fab, Deps: []string{"BALM0001", "P7dR8mSH"}},
			{ID: "ways-old", Number: "26.3.0.2", Type: "release", Age: 25, Games: bothMC, Loaders: fab, Deps: []string{"BALM0001", "P7dR8mSH"}}}},
		{ID: "TRAV0001", Slug: "travelers", Title: "Traveler's Backpack", Versions: []fakeVersion{
			{ID: "trav-1", Number: "10.0", Type: "release", Age: 3, Games: bothMC, Loaders: fab, Deps: []string{"BALM0001"}}}},
		{ID: "LNmOgSWi", Slug: "create", Title: "Create", Versions: []fakeVersion{
			{ID: "cre-263", Number: "6.0.8", Type: "release", Age: 4, Games: bothMC, Loaders: fab}}},
		{ID: "ONLY0001", Slug: "only262", Title: "Only 26.2", Versions: []fakeVersion{
			{ID: "only-1", Number: "1.0", Type: "release", Age: 40, Games: []string{"26.2"}, Loaders: fab}}},
		{ID: "NOCO0001", Slug: "oldmod", Title: "Old Mod", Versions: []fakeVersion{
			{ID: "old-1204", Number: "1.0", Type: "release", Age: 400, Games: []string{"1.20.4"}, Loaders: fab}}},
		{ID: "BROK0001", Slug: "broken", Title: "Broken", Versions: []fakeVersion{
			{ID: "brok-1", Number: "1.0", Type: "release", Age: 0, Games: bothMC, Loaders: fab, Deps: []string{"BOOM0001"}}}},
		{ID: "NEED0001", Slug: "needy", Title: "Needy", Versions: []fakeVersion{
			{ID: "need-1", Number: "1.0", Type: "release", Age: 0, Games: bothMC, Loaders: fab, Deps: []string{"ONLY0001"}}}},
		{ID: "BOOM0001", Slug: "boom", Title: "Boom", Versions: []fakeVersion{
			{ID: "boom-1", Number: "1.0", Type: "release", Age: 0, Games: bothMC, Loaders: fab}}},
	}
}

var catalogDay = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func (c *modCatalog) project(idOrSlug string) (fakeProject, bool) {
	for _, p := range c.projects {
		if p.ID == idOrSlug || p.Slug == idOrSlug {
			return p, true
		}
	}
	return fakeProject{}, false
}

func (c *modCatalog) isDown(p fakeProject) bool {
	d := c.down.Load()
	return d != nil && (slices.Contains(*d, "*") || slices.Contains(*d, p.ID) || slices.Contains(*d, p.Slug))
}

// jar writes a mod's jar and makes the catalog recognise its SHA-1 as versionID.
func (c *modCatalog) jar(t *testing.T, e *env, file, versionID string, content []byte) {
	t.Helper()
	putJar(t, e, file, content)
	sum := sha1.Sum(content)
	c.mu.Lock()
	c.hashes[hex.EncodeToString(sum[:])] = versionID
	c.mu.Unlock()
}

func apiVersion(p fakeProject, v fakeVersion) map[string]any {
	deps := []map[string]any{}
	for _, d := range v.Deps {
		deps = append(deps, map[string]any{"project_id": d, "version_id": nil, "dependency_type": "required"})
	}
	return map[string]any{"id": v.ID, "project_id": p.ID, "version_number": v.Number, "version_type": v.Type,
		"date_published": catalogDay.AddDate(0, 0, -v.Age), "game_versions": v.Games, "loaders": v.Loaders, "dependencies": deps,
		"files": []map[string]any{{"filename": p.Slug + "-" + v.Number + ".jar", "primary": true, "hashes": map[string]string{"sha1": strings.Repeat("a", 40)}}}}
}

func jsonList(q string) []string {
	var out []string
	_ = json.Unmarshal([]byte(q), &out)
	return out
}

func newModCatalog(t *testing.T) *modCatalog {
	t.Helper()
	c := &modCatalog{projects: defaultCatalog(), hashes: map[string]string{}}
	c.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.calls.Add(1)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case len(parts) == 4 && parts[1] == "project" && parts[3] == "version":
			p, ok := c.project(parts[2])
			if !ok {
				http.NotFound(w, r)
				return
			}
			c.mu.Lock()
			wait := c.held[p.Slug]
			c.mu.Unlock()
			if wait != nil {
				<-wait
			}
			if c.isDown(p) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			loaders, games := jsonList(r.URL.Query().Get("loaders")), jsonList(r.URL.Query().Get("game_versions"))
			out := []map[string]any{}
			for _, v := range p.Versions {
				if (len(loaders) == 0 || slices.ContainsFunc(loaders, func(l string) bool { return slices.Contains(v.Loaders, l) })) &&
					(len(games) == 0 || slices.ContainsFunc(games, func(g string) bool { return slices.Contains(v.Games, g) })) {
					out = append(out, apiVersion(p, v))
				}
			}
			reply(out)
		case len(parts) == 3 && parts[1] == "version":
			for _, p := range c.projects {
				for _, v := range p.Versions {
					if v.ID == parts[2] {
						if c.isDown(p) {
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						reply(apiVersion(p, v))
						return
					}
				}
			}
			http.NotFound(w, r)
		case len(parts) == 2 && parts[1] == "version_files" && r.Method == http.MethodPost:
			if d := c.down.Load(); d != nil && slices.Contains(*d, "*") {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var in struct{ Hashes []string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			out := map[string]any{}
			c.mu.Lock()
			for _, h := range in.Hashes {
				if vid, ok := c.hashes[h]; ok {
					for _, p := range c.projects {
						for _, v := range p.Versions {
							if v.ID == vid {
								out[h] = apiVersion(p, v)
							}
						}
					}
				}
			}
			c.mu.Unlock()
			reply(out)
		case len(parts) == 2 && parts[1] == "projects":
			out := []map[string]any{}
			for _, id := range jsonList(r.URL.Query().Get("ids")) {
				if p, ok := c.project(id); ok {
					if c.isDown(p) {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					out = append(out, map[string]any{"id": p.ID, "slug": p.Slug, "title": p.Title, "icon_url": "", "project_type": "mod"})
				}
			}
			reply(out)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(c.srv.Close)
	return c
}

func (c *modCatalog) client() *modrinth.Client {
	return &modrinth.Client{BaseURL: c.srv.URL, HTTP: c.srv.Client(), UserAgent: "warden/test"}
}

// hold makes the versions of a project answer only once release is called (a slow site).
func (c *modCatalog) hold(slug string) (release func()) {
	ch := make(chan struct{})
	c.mu.Lock()
	if c.held == nil {
		c.held = map[string]chan struct{}{}
	}
	c.held[slug] = ch
	c.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { close(ch) }) }
}

// setDown makes these projects unreachable.
func (c *modCatalog) setDown(ids ...string) { c.down.Store(&ids) }
