// Package modrinth reads Modrinth's public API: mod search and modpack
// versions. Warden never downloads mods itself; the image does.
package modrinth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Errors (codes modrinth_unavailable, not_found).
var (
	ErrUnavailable = errors.New("modrinth: unavailable")
	ErrNotFound    = errors.New("modrinth: not found")
)

const (
	timeout   = 10 * time.Second
	maxBody   = 4 << 20
	cacheTTL  = 5 * time.Minute
	cacheSize = 256
)

// PublicURL is Modrinth's public API, without /v2.
const PublicURL = "https://api.modrinth.com"

// Client talks to api.modrinth.com (BaseURL without /v2).
type Client struct {
	BaseURL   string
	HTTP      *http.Client
	UserAgent string // "warden/<version>": nothing personal

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	body []byte
	at   time.Time
}

// Hit is one search result.
type Hit struct {
	Slug        string `json:"slug"`
	ProjectID   string `json:"projectId"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Description string `json:"description"`
	IconURL     string `json:"iconUrl"`
	Downloads   int64  `json:"downloads"`
	ServerSide  string `json:"serverSide"`
}

// PackVersion is one version of a modpack.
type PackVersion struct {
	ProjectSlug   string `json:"projectSlug"`
	ProjectTitle  string `json:"projectTitle"`
	VersionID     string `json:"versionId"`
	VersionNumber string `json:"versionNumber"`
	MCVersion     string `json:"mcVersion"`
	Loader        string `json:"loader"`
	Type          string `json:"type"` // release | beta | alpha
}

var paperLoaders = []string{"categories:paper", "categories:spigot", "categories:bukkit", "categories:purpur"}

// Search finds projects for a loader and Minecraft version. Projects that do
// not run on a server are left out.
func (c *Client) Search(ctx context.Context, query, loader, mcVersion, projectType string, limit int) ([]Hit, error) {
	loaders := []string{"categories:" + loader}
	if loader == "paper" {
		loaders = paperLoaders
	}
	f := [][]string{loaders}
	if mcVersion != "" {
		f = append(f, []string{"versions:" + mcVersion})
	}
	f = append(f, []string{"project_type:" + projectType})
	hits, err := c.search(ctx, query, f, limit)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(hits, func(h Hit) bool { return h.ServerSide == "unsupported" }), nil
}

// SearchPacks finds modpacks by name. Those not meant for a server stay in
// (ServerSide says so): an admin looks for a pack they know exists.
func (c *Client) SearchPacks(ctx context.Context, query string, limit int) ([]Hit, error) {
	return c.search(ctx, query, [][]string{{"project_type:modpack"}}, limit)
}

// Pack reads a modpack by slug or id. Modrinth does not name its author here.
func (c *Client) Pack(ctx context.Context, slugOrID string) (Hit, error) {
	var p struct {
		ID, Slug, Title, Description string
		ProjectType                  string `json:"project_type"`
		IconURL                      string `json:"icon_url"`
		Downloads                    int64
		ServerSide                   string `json:"server_side"`
	}
	if err := c.get(ctx, "/v2/project/"+url.PathEscape(slugOrID), &p); err != nil {
		return Hit{}, err
	}
	if p.ProjectType != "modpack" {
		return Hit{}, ErrNotFound
	}
	return Hit{Slug: p.Slug, ProjectID: p.ID, Title: p.Title, Description: p.Description, IconURL: p.IconURL,
		Downloads: p.Downloads, ServerSide: p.ServerSide}, nil
}

func (c *Client) search(ctx context.Context, query string, facets [][]string, limit int) ([]Hit, error) {
	fb, _ := json.Marshal(facets)
	q := url.Values{"query": {query}, "limit": {strconv.Itoa(limit)}, "facets": {string(fb)}}
	var res struct {
		Hits []struct {
			Slug        string `json:"slug"`
			ProjectID   string `json:"project_id"`
			Title       string `json:"title"`
			Author      string `json:"author"`
			Description string `json:"description"`
			IconURL     string `json:"icon_url"`
			Downloads   int64  `json:"downloads"`
			ServerSide  string `json:"server_side"`
		} `json:"hits"`
	}
	if err := c.get(ctx, "/v2/search?"+q.Encode(), &res); err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, h := range res.Hits {
		hits = append(hits, Hit(h))
	}
	return hits, nil
}

var packLoaders = []string{"fabric", "neoforge", "forge", "quilt"}

// PackVersions lists a modpack's versions, newest first.
func (c *Client) PackVersions(ctx context.Context, slugOrID string) ([]PackVersion, error) {
	var project struct {
		ID, Slug, Title string
	}
	if err := c.get(ctx, "/v2/project/"+url.PathEscape(slugOrID), &project); err != nil {
		return nil, err
	}
	var versions []struct {
		ID            string   `json:"id"`
		VersionNumber string   `json:"version_number"`
		GameVersions  []string `json:"game_versions"`
		Loaders       []string `json:"loaders"`
		VersionType   string   `json:"version_type"`
	}
	if err := c.get(ctx, "/v2/project/"+url.PathEscape(project.ID)+"/version?include_changelog=false", &versions); err != nil {
		return nil, err
	}
	out := make([]PackVersion, 0, len(versions))
	for _, v := range versions {
		pv := PackVersion{ProjectSlug: project.Slug, ProjectTitle: project.Title, VersionID: v.ID, VersionNumber: v.VersionNumber, Type: v.VersionType}
		if len(v.GameVersions) > 0 {
			pv.MCVersion = v.GameVersions[0]
		}
		if i := slices.IndexFunc(v.Loaders, func(l string) bool { return slices.Contains(packLoaders, l) }); i >= 0 {
			pv.Loader = v.Loaders[i]
		}
		out = append(out, pv)
	}
	return out, nil
}

// PackVersion returns a modpack version: the latest release when version is
// "", else the one with that id or version number.
func (c *Client) PackVersion(ctx context.Context, slugOrID, version string) (PackVersion, error) {
	versions, err := c.PackVersions(ctx, slugOrID)
	if err != nil {
		return PackVersion{}, err
	}
	pick := slices.IndexFunc(versions, func(v PackVersion) bool {
		return version == "" && v.Type == "release" || version != "" && (v.VersionID == version || v.VersionNumber == version)
	})
	if pick < 0 && version == "" && len(versions) > 0 {
		pick = 0
	}
	if pick < 0 {
		return PackVersion{}, ErrNotFound
	}
	return versions[pick], nil
}

// get fetches path (cached for a few minutes) and decodes it into out.
func (c *Client) get(ctx context.Context, path string, out any) error {
	body, err := c.fetch(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return nil
}

func (c *Client) fetch(ctx context.Context, path string) ([]byte, error) {
	c.mu.Lock()
	if e, ok := c.cache[path]; ok && time.Since(e.at) < cacheTTL {
		c.mu.Unlock()
		return e.body, nil
	}
	c.mu.Unlock()
	body, err := c.send(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.cache == nil || len(c.cache) >= cacheSize {
		c.cache = map[string]cached{}
	}
	c.cache[path] = cached{body: body, at: time.Now()}
	c.mu.Unlock()
	return body, nil
}

// post sends a JSON body (never cached) and decodes the answer into out.
func (c *Client) post(ctx context.Context, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	body, err := c.send(ctx, http.MethodPost, path, b)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: bad answer", ErrUnavailable)
	}
	return nil
}

// send makes the request, retried once after a network error, a 429 (after
// Retry-After, at most 30 s) or a 5xx.
func (c *Client) send(ctx context.Context, method, path string, in []byte) ([]byte, error) {
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		body, wait, err := c.once(ctx, method, path, in)
		if err == nil || !errors.Is(err, ErrUnavailable) || wait < 0 {
			return body, err
		}
		last = err
		if attempt == 0 {
			select {
			case <-ctx.Done():
				return nil, last
			case <-time.After(wait):
			}
		}
	}
	return nil, last
}

// once sends the request; wait < 0 means "do not retry".
func (c *Client) once(ctx context.Context, method, path string, in []byte) ([]byte, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var rd io.Reader
	if in != nil {
		rd = bytes.NewReader(in)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return nil, -1, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, time.Second, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, -1, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		wait := 5 * time.Second
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
			wait = min(time.Duration(s)*time.Second, 30*time.Second)
		}
		return nil, wait, fmt.Errorf("%w: status 429", ErrUnavailable)
	case resp.StatusCode >= 500:
		return nil, time.Second, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, -1, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, -1, fmt.Errorf("%w: response too large or cut", ErrUnavailable)
	}
	return body, 0, nil
}

// Version is one version of a project, with its primary file.
type Version struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"projectId"`
	Number       string    `json:"number"`
	Type         string    `json:"type"` // release | beta | alpha
	FileName     string    `json:"fileName"`
	SHA1         string    `json:"sha1"`
	URL          string    `json:"url"` // the primary file's download address
	Date         time.Time `json:"date"`
	GameVersions []string  `json:"gameVersions"`
	Loaders      []string  `json:"loaders"`
	RequiredDeps []Dep     `json:"requiredDeps"`
}

// Dep is a required dependency; VersionID "" when no version is imposed.
type Dep struct {
	ProjectID string `json:"projectId"`
	VersionID string `json:"versionId"`
}

// Project is a project's identity.
type Project struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	IconURL     string `json:"iconUrl"`
	PageURL     string `json:"pageUrl"`
	ProjectType string `json:"projectType"`
}

type apiVersion struct {
	ID            string    `json:"id"`
	ProjectID     string    `json:"project_id"`
	VersionNumber string    `json:"version_number"`
	VersionType   string    `json:"version_type"`
	DatePublished time.Time `json:"date_published"`
	GameVersions  []string  `json:"game_versions"`
	Loaders       []string  `json:"loaders"`
	Dependencies  []struct {
		ProjectID      *string `json:"project_id"`
		VersionID      *string `json:"version_id"`
		DependencyType string  `json:"dependency_type"`
	} `json:"dependencies"`
	Files []struct {
		Hashes   map[string]string `json:"hashes"`
		Filename string            `json:"filename"`
		Primary  bool              `json:"primary"`
		URL      string            `json:"url"`
	} `json:"files"`
}

func (a apiVersion) version() Version {
	v := Version{ID: a.ID, ProjectID: a.ProjectID, Number: a.VersionNumber, Type: a.VersionType, Date: a.DatePublished,
		GameVersions: a.GameVersions, Loaders: a.Loaders, RequiredDeps: []Dep{}}
	for i, f := range a.Files {
		if f.Primary || i == 0 {
			v.FileName, v.SHA1, v.URL = f.Filename, f.Hashes["sha1"], f.URL
		}
		if f.Primary {
			break
		}
	}
	for _, d := range a.Dependencies {
		if d.DependencyType != "required" || d.ProjectID == nil || *d.ProjectID == "" {
			continue
		}
		dep := Dep{ProjectID: *d.ProjectID}
		if d.VersionID != nil {
			dep.VersionID = *d.VersionID
		}
		v.RequiredDeps = append(v.RequiredDeps, dep)
	}
	return v
}

func jsonList(items ...string) string {
	b, _ := json.Marshal(items)
	return string(b)
}

// Versions lists a project's versions for a loader and Minecraft version, newest first.
func (c *Client) Versions(ctx context.Context, idOrSlug, loader, mc string) ([]Version, error) {
	q := url.Values{"include_changelog": {"false"}}
	if loader != "" {
		q.Set("loaders", jsonList(loader))
	}
	if mc != "" {
		q.Set("game_versions", jsonList(mc))
	}
	var raw []apiVersion
	if err := c.get(ctx, "/v2/project/"+url.PathEscape(idOrSlug)+"/version?"+q.Encode(), &raw); err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(raw))
	for _, a := range raw {
		out = append(out, a.version())
	}
	return out, nil
}

// Version reads one version by id.
func (c *Client) Version(ctx context.Context, id string) (Version, error) {
	var a apiVersion
	if err := c.get(ctx, "/v2/version/"+url.PathEscape(id), &a); err != nil {
		return Version{}, err
	}
	return a.version(), nil
}

// ByHashes finds the versions whose file has one of these SHA-1 hashes; unknown ones are absent.
func (c *Client) ByHashes(ctx context.Context, sha1s []string) (map[string]Version, error) {
	raw := map[string]apiVersion{}
	if err := c.post(ctx, "/v2/version_files", map[string]any{"hashes": sha1s, "algorithm": "sha1"}, &raw); err != nil {
		return nil, err
	}
	out := make(map[string]Version, len(raw))
	for h, a := range raw {
		out[h] = a.version()
	}
	return out, nil
}

// Projects reads several projects at once.
func (c *Client) Projects(ctx context.Context, ids []string) ([]Project, error) {
	var raw []struct {
		ID          string `json:"id"`
		Slug        string `json:"slug"`
		Title       string `json:"title"`
		IconURL     string `json:"icon_url"`
		ProjectType string `json:"project_type"`
	}
	if err := c.get(ctx, "/v2/projects?"+url.Values{"ids": {jsonList(ids...)}}.Encode(), &raw); err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(raw))
	for _, p := range raw {
		out = append(out, Project{ID: p.ID, Slug: p.Slug, Title: p.Title, IconURL: p.IconURL, ProjectType: p.ProjectType,
			PageURL: "https://modrinth.com/" + p.ProjectType + "/" + p.Slug})
	}
	return out, nil
}
