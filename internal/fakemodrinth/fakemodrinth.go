// Package fakemodrinth is a stand-in for api.modrinth.com in end-to-end tests:
// a few Fabric mods whose jars are generated on the fly, so a pull request's
// tests never spend the real API's rate limit. Warden reaches it through
// WARDEN_MODRINTH_URL, and so does the server image (MODRINTH_API_BASE_URL).
package fakemodrinth

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/sha1" //nolint:gosec // Modrinth names files by SHA-1
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

type project struct {
	ID, Slug, Title, Description, ServerSide string
}

type version struct {
	ID, ProjectID, Number, Type string
	Date                        time.Time
	MC                          []string
	Deps                        []string // required project IDs
	jar                         []byte
}

func (v version) fileName(p project) string { return p.Slug + "-" + v.Number + ".jar" }

// Catalog is what the fake serves. Projects keep their real Modrinth IDs so a
// reference copied from modrinth.com means the same mod here; version IDs have
// the real shape (8 letters or digits), which mc-image-helper checks.
type Catalog struct {
	projects []project
	versions []version // newest first within a project
}

// Default is the catalogue the e2e journeys need: Chunky (two releases for
// 26.3, one for 26.4) needs Fabric API; Lithium has no 26.4 build. Version
// numbers look like the real ones: Warden shows them, and Lithium's carries
// its Minecraft version.
func Default() *Catalog {
	day := func(d int) time.Time { return time.Date(2026, 10, d, 12, 0, 0, 0, time.UTC) }
	c := &Catalog{
		projects: []project{
			{ID: "fALzjamp", Slug: "chunky", Title: "Chunky", Description: "Pre-generates chunks", ServerSide: "required"},
			{ID: "gvQqBUqZ", Slug: "lithium", Title: "Lithium", Description: "Optimises the game", ServerSide: "optional"},
			{ID: "P7dR8mSH", Slug: "fabric-api", Title: "Fabric API", Description: "Core library", ServerSide: "required"},
		},
		versions: []version{
			{ID: "Chk264aa", ProjectID: "fALzjamp", Number: "1.4.30", Type: "release", Date: day(20), MC: []string{"26.4"}, Deps: []string{"P7dR8mSH"}},
			{ID: "Chk263bb", ProjectID: "fALzjamp", Number: "1.4.20", Type: "release", Date: day(10), MC: []string{"26.3"}, Deps: []string{"P7dR8mSH"}},
			{ID: "Chk263aa", ProjectID: "fALzjamp", Number: "1.4.10", Type: "release", Date: day(1), MC: []string{"26.3"}, Deps: []string{"P7dR8mSH"}},
			{ID: "Lit263aa", ProjectID: "gvQqBUqZ", Number: "mc26.3-0.15.0-fabric", Type: "release", Date: day(5), MC: []string{"26.3"}},
			{ID: "Fap264aa", ProjectID: "P7dR8mSH", Number: "0.140.0", Type: "release", Date: day(18), MC: []string{"26.4"}},
			{ID: "Fap263aa", ProjectID: "P7dR8mSH", Number: "0.139.0", Type: "release", Date: day(3), MC: []string{"26.3"}},
		},
	}
	for i := range c.versions {
		v := &c.versions[i]
		p, _ := c.project(v.ProjectID)
		v.jar = modJar(p, *v, c)
	}
	return c
}

// modJar is the smallest jar Fabric loads: a fabric.mod.json and no code.
func modJar(p project, v version, c *Catalog) []byte {
	depends := map[string]string{"fabricloader": "*", "minecraft": "~" + v.MC[0]}
	for _, d := range v.Deps {
		if dp, ok := c.project(d); ok {
			depends[dp.Slug] = "*"
		}
	}
	meta, _ := json.Marshal(map[string]any{"schemaVersion": 1, "id": p.Slug, "version": v.Number,
		"name": p.Title, "description": p.Description, "environment": "*", "depends": depends})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// A fixed date keeps the bytes, and so the hashes, the same on every run.
	// Stored, not deflated: the bytes do not depend on the compressor's version.
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "fabric.mod.json", Method: zip.Store, Modified: v.Date})
	_, _ = w.Write(meta)
	_ = zw.Close()
	return buf.Bytes()
}

func (c *Catalog) project(idOrSlug string) (project, bool) {
	for _, p := range c.projects {
		if p.ID == idOrSlug || p.Slug == idOrSlug {
			return p, true
		}
	}
	return project{}, false
}

func (c *Catalog) version(id string) (version, bool) {
	for _, v := range c.versions {
		if v.ID == id {
			return v, true
		}
	}
	return version{}, false
}

// Handler serves the Modrinth v2 routes Warden and the image's mc-image-helper call.
func (c *Catalog) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/search", c.search)
	mux.HandleFunc("GET /v2/project/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, ok := c.project(r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, c.projectJSON(p))
	})
	mux.HandleFunc("GET /v2/projects", func(w http.ResponseWriter, r *http.Request) {
		ids, err := jsonParam(r, "ids")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out := []any{}
		for _, id := range ids {
			if p, ok := c.project(id); ok {
				out = append(out, c.projectJSON(p))
			}
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /v2/project/{id}/version", func(w http.ResponseWriter, r *http.Request) {
		p, ok := c.project(r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		loaders, err := jsonParam(r, "loaders")
		mcs, err2 := jsonParam(r, "game_versions")
		if err = cmp.Or(err, err2); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out := []any{}
		for _, v := range c.versions {
			if v.ProjectID == p.ID && (len(loaders) == 0 || slices.Contains(loaders, "fabric")) &&
				(len(mcs) == 0 || slices.ContainsFunc(v.MC, func(m string) bool { return slices.Contains(mcs, m) })) {
				out = append(out, c.versionJSON(r, v))
			}
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /v2/version/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, ok := c.version(r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, c.versionJSON(r, v))
	})
	mux.HandleFunc("GET /v2/versions", func(w http.ResponseWriter, r *http.Request) {
		ids, err := jsonParam(r, "ids")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out := []any{}
		for _, id := range ids {
			if v, ok := c.version(id); ok {
				out = append(out, c.versionJSON(r, v))
			}
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("POST /v2/version_files", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Hashes    []string `json:"hashes"`
			Algorithm string   `json:"algorithm"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Algorithm != "sha1" {
			http.Error(w, "want sha1 hashes", http.StatusBadRequest)
			return
		}
		out := map[string]any{}
		for _, v := range c.versions {
			if h := sha1Hex(v.jar); slices.Contains(in.Hashes, h) {
				out[h] = c.versionJSON(r, v)
			}
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /files/{id}/{name}", func(w http.ResponseWriter, r *http.Request) {
		v, ok := c.version(r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/java-archive")
		_, _ = w.Write(v.jar)
	})
	return mux
}

func (c *Catalog) search(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(r.URL.Query().Get("query"))
	// Only mods here: a search for modpacks finds nothing.
	facets := r.URL.Query().Get("facets")
	modpacks := strings.Contains(facets, "project_type:modpack")
	hits := []any{}
	for _, p := range c.projects {
		if !modpacks && (strings.Contains(p.Slug, q) || strings.Contains(strings.ToLower(p.Title), q)) && c.hasVersionFor(p, facets) {
			hits = append(hits, map[string]any{"slug": p.Slug, "project_id": p.ID, "title": p.Title, "author": "fake",
				"description": p.Description, "icon_url": "", "downloads": 1000, "server_side": p.ServerSide, "project_type": "mod"})
		}
	}
	writeJSON(w, map[string]any{"hits": hits, "offset": 0, "limit": len(hits), "total_hits": len(hits)})
}

// hasVersionFor: a "versions:26.3" facet keeps only projects with a build for it.
func (c *Catalog) hasVersionFor(p project, facets string) bool {
	_, after, ok := strings.Cut(facets, `"versions:`)
	if !ok {
		return true
	}
	mc, _, _ := strings.Cut(after, `"`)
	return slices.ContainsFunc(c.versions, func(v version) bool { return v.ProjectID == p.ID && slices.Contains(v.MC, mc) })
}

func (c *Catalog) projectJSON(p project) map[string]any {
	ids, mcs := []string{}, []string{}
	for _, v := range c.versions {
		if v.ProjectID == p.ID {
			ids = append(ids, v.ID)
			for _, m := range v.MC {
				if !slices.Contains(mcs, m) {
					mcs = append(mcs, m)
				}
			}
		}
	}
	return map[string]any{"id": p.ID, "slug": p.Slug, "title": p.Title, "description": p.Description, "project_type": "mod",
		"icon_url": "", "server_side": p.ServerSide, "client_side": "optional", "loaders": []string{"fabric"},
		"game_versions": mcs, "versions": ids}
}

func (c *Catalog) versionJSON(r *http.Request, v version) map[string]any {
	p, _ := c.project(v.ProjectID)
	deps := []any{}
	for _, d := range v.Deps {
		deps = append(deps, map[string]any{"project_id": d, "version_id": nil, "dependency_type": "required"})
	}
	sum := sha512.Sum512(v.jar)
	name := v.fileName(p)
	return map[string]any{"id": v.ID, "project_id": v.ProjectID, "name": p.Title + " " + v.Number, "version_number": v.Number,
		"version_type": v.Type, "date_published": v.Date, "game_versions": v.MC, "loaders": []string{"fabric"},
		"dependencies": deps, "files": []any{map[string]any{
			"hashes":   map[string]string{"sha1": sha1Hex(v.jar), "sha512": hex.EncodeToString(sum[:])},
			"url":      fmt.Sprintf("http://%s/files/%s/%s", r.Host, v.ID, name),
			"filename": name, "primary": true, "size": len(v.jar),
		}}}
}

func sha1Hex(b []byte) string {
	sum := sha1.Sum(b) //nolint:gosec // Modrinth names files by SHA-1
	return hex.EncodeToString(sum[:])
}

// jsonParam reads a Modrinth list parameter such as loaders=["fabric"].
// A malformed one is an error, as on Modrinth: an encoding bug in Warden shows.
func jsonParam(r *http.Request, key string) ([]string, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(v), &out); err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	return out, nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
