// Package modrinth reads Modrinth's public API: mod search and modpack
// versions. Warden never downloads mods itself; the image does.
package modrinth

import (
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
	fb, _ := json.Marshal(f)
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
		if h.ServerSide == "unsupported" {
			continue
		}
		hits = append(hits, Hit(h))
	}
	return hits, nil
}

var packLoaders = []string{"fabric", "neoforge", "forge", "quilt"}

// PackVersion returns a modpack version: the latest release when version is
// "", else the one with that id or version number.
func (c *Client) PackVersion(ctx context.Context, slugOrID, version string) (PackVersion, error) {
	var project struct {
		ID, Slug, Title string
	}
	if err := c.get(ctx, "/v2/project/"+url.PathEscape(slugOrID), &project); err != nil {
		return PackVersion{}, err
	}
	var versions []struct {
		ID            string   `json:"id"`
		VersionNumber string   `json:"version_number"`
		GameVersions  []string `json:"game_versions"`
		Loaders       []string `json:"loaders"`
		VersionType   string   `json:"version_type"`
	}
	if err := c.get(ctx, "/v2/project/"+url.PathEscape(project.ID)+"/version?include_changelog=false", &versions); err != nil {
		return PackVersion{}, err
	}
	pick := -1
	for i, v := range versions {
		if version == "" && v.VersionType == "release" || version != "" && (v.ID == version || v.VersionNumber == version) {
			pick = i
			break
		}
	}
	if pick < 0 && version == "" && len(versions) > 0 {
		pick = 0
	}
	if pick < 0 {
		return PackVersion{}, ErrNotFound
	}
	v := versions[pick]
	pv := PackVersion{ProjectSlug: project.Slug, ProjectTitle: project.Title, VersionID: v.ID, VersionNumber: v.VersionNumber}
	if len(v.GameVersions) > 0 {
		pv.MCVersion = v.GameVersions[0]
	}
	for _, l := range v.Loaders {
		if slices.Contains(packLoaders, l) {
			pv.Loader = l
			break
		}
	}
	return pv, nil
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

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, fmt.Errorf("%w: response too large or cut", ErrUnavailable)
	}
	c.mu.Lock()
	if c.cache == nil || len(c.cache) >= cacheSize {
		c.cache = map[string]cached{}
	}
	c.cache[path] = cached{body: body, at: time.Now()}
	c.mu.Unlock()
	return body, nil
}
