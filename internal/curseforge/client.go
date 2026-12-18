// Package curseforge reads CurseForge's API with the admin's key: mod search,
// files and their dependencies, and file lookup by fingerprint. Warden never
// downloads mods itself; the image does.
package curseforge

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
	"strings"
	"time"
)

// Errors (codes curseforge.key_missing, curseforge.key_refused,
// mods.api_unreachable, not_found). None carries the key or the URL.
var (
	ErrKeyMissing  = errors.New("curseforge: no API key")
	ErrKeyRefused  = errors.New("curseforge: API key refused")
	ErrUnavailable = errors.New("curseforge: unavailable")
	ErrNotFound    = errors.New("curseforge: not found")
)

const (
	gameID        = 432
	classMods     = 6
	classPlugins  = 5
	classPacks    = 4471
	timeout       = 10 * time.Second
	maxBody       = 4 << 20
	batch         = 100 // ids per request: 358 mods in one answer passed maxBody
	defaultWait   = 5 * time.Second
	maxRetryAfter = 30 * time.Second
)

// Client talks to api.curseforge.com (BaseURL without /v1).
type Client struct {
	BaseURL string
	Key     string // "" → ErrKeyMissing without any call
	HTTP    *http.Client
}

// Mod is a CurseForge project.
type Mod struct {
	ID                int64  `json:"id"`
	Slug              string `json:"slug"`
	Name              string `json:"name"`
	Summary           string `json:"summary"`
	Author            string `json:"author"`
	LogoURL           string `json:"logoUrl"`
	PageURL           string `json:"pageUrl"`
	Downloads         int64  `json:"downloads"`
	AllowDistribution bool   `json:"allowDistribution"` // false: the image cannot download its files
	ClassID           int    `json:"classId"`
}

// File is one file of a project.
type File struct {
	ID           int64     `json:"id"`
	ModID        int64     `json:"modId"`
	DisplayName  string    `json:"displayName"`
	FileName     string    `json:"fileName"`
	ReleaseType  int       `json:"releaseType"` // 1 release, 2 beta, 3 alpha
	Date         time.Time `json:"date"`
	GameVersions []string  `json:"gameVersions"`
	RequiredDeps []int64   `json:"requiredDeps"`
	Fingerprint  uint32    `json:"fingerprint"`
	Available    bool      `json:"available"`
	DownloadURL  string    `json:"downloadUrl"` // "" when the author forbids third-party downloads
}

// loaderType is CurseForge's modLoaderType (0: any, used for plugins).
func loaderType(loader string) string {
	switch loader {
	case "fabric":
		return "4"
	case "neoforge":
		return "6"
	case "forge":
		return "1"
	case "quilt":
		return "5"
	}
	return "0"
}

type apiMod struct {
	ID                   int64  `json:"id"`
	Slug                 string `json:"slug"`
	Name                 string `json:"name"`
	Summary              string `json:"summary"`
	DownloadCount        int64  `json:"downloadCount"`
	ClassID              int    `json:"classId"`
	AllowModDistribution *bool  `json:"allowModDistribution"`
	Links                struct {
		WebsiteURL string `json:"websiteUrl"`
	} `json:"links"`
	Logo *struct {
		ThumbnailURL string `json:"thumbnailUrl"`
	} `json:"logo"`
	Authors []struct {
		Name string `json:"name"`
	} `json:"authors"`
}

func (m apiMod) mod() Mod {
	out := Mod{ID: m.ID, Slug: m.Slug, Name: m.Name, Summary: m.Summary, Downloads: m.DownloadCount,
		ClassID: m.ClassID, PageURL: m.Links.WebsiteURL, AllowDistribution: m.AllowModDistribution == nil || *m.AllowModDistribution}
	if m.Logo != nil {
		out.LogoURL = m.Logo.ThumbnailURL
	}
	if len(m.Authors) > 0 {
		out.Author = m.Authors[0].Name
	}
	return out
}

type apiFile struct {
	ID              int64     `json:"id"`
	ModID           int64     `json:"modId"`
	IsAvailable     bool      `json:"isAvailable"`
	DisplayName     string    `json:"displayName"`
	FileName        string    `json:"fileName"`
	ReleaseType     int       `json:"releaseType"`
	FileDate        time.Time `json:"fileDate"`
	FileFingerprint uint32    `json:"fileFingerprint"`
	DownloadURL     *string   `json:"downloadUrl"`
	GameVersions    []string  `json:"gameVersions"`
	Dependencies    []struct {
		ModID        int64 `json:"modId"`
		RelationType int   `json:"relationType"`
	} `json:"dependencies"`
}

func (f apiFile) file() File {
	out := File{ID: f.ID, ModID: f.ModID, DisplayName: f.DisplayName, FileName: f.FileName, ReleaseType: f.ReleaseType,
		Date: f.FileDate, GameVersions: f.GameVersions, Fingerprint: f.FileFingerprint, Available: f.IsAvailable, RequiredDeps: []int64{}}
	if f.DownloadURL != nil {
		out.DownloadURL = *f.DownloadURL
	}
	for _, d := range f.Dependencies {
		if d.RelationType == 3 { // RequiredDependency
			out.RequiredDeps = append(out.RequiredDeps, d.ModID)
		}
	}
	return out
}

// Test checks that the key is accepted.
func (c *Client) Test(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "/v1/games/"+strconv.Itoa(gameID), nil, nil)
}

// Search finds mods (or Bukkit plugins) for a loader and Minecraft version, most popular first.
func (c *Client) Search(ctx context.Context, query, loader, mc string, plugins bool, limit int) ([]Mod, error) {
	q := url.Values{"gameId": {strconv.Itoa(gameID)}, "searchFilter": {query}, "sortField": {"2"}, "sortOrder": {"desc"},
		"pageSize": {strconv.Itoa(limit)}}
	if plugins {
		q.Set("classId", strconv.Itoa(classPlugins))
		q.Set("modLoaderType", "0")
	} else {
		q.Set("classId", strconv.Itoa(classMods))
		q.Set("modLoaderType", loaderType(loader))
	}
	if mc != "" {
		q.Set("gameVersion", mc)
	}
	return c.search(ctx, q)
}

// SearchPacks finds modpacks by name, most popular first.
func (c *Client) SearchPacks(ctx context.Context, query string, limit int) ([]Mod, error) {
	return c.search(ctx, url.Values{"gameId": {strconv.Itoa(gameID)}, "classId": {strconv.Itoa(classPacks)}, "searchFilter": {query},
		"sortField": {"2"}, "sortOrder": {"desc"}, "pageSize": {strconv.Itoa(limit)}})
}

// Pack reads a modpack by slug.
func (c *Client) Pack(ctx context.Context, slug string) (Mod, error) {
	found, err := c.search(ctx, url.Values{"gameId": {strconv.Itoa(gameID)}, "classId": {strconv.Itoa(classPacks)}, "slug": {slug}})
	if err != nil {
		return Mod{}, err
	}
	if len(found) == 0 {
		return Mod{}, ErrNotFound
	}
	return found[0], nil
}

func (c *Client) search(ctx context.Context, q url.Values) ([]Mod, error) {
	var out struct{ Data []apiMod }
	if err := c.do(ctx, http.MethodGet, "/v1/mods/search?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	mods := make([]Mod, 0, len(out.Data))
	for _, m := range out.Data {
		mods = append(mods, m.mod())
	}
	return mods, nil
}

// Mod reads a project by numeric id or by slug.
func (c *Client) Mod(ctx context.Context, idOrSlug string) (Mod, error) {
	return c.ModFor(ctx, idOrSlug, false)
}

// ModFor is Mod for a kind of server: a slug can name both a mod and a Bukkit
// plugin ("clumps"), and the class plugins says which one comes first.
func (c *Client) ModFor(ctx context.Context, idOrSlug string, plugins bool) (Mod, error) {
	if _, err := strconv.ParseInt(idOrSlug, 10, 64); err == nil {
		var out struct{ Data apiMod }
		if err := c.do(ctx, http.MethodGet, "/v1/mods/"+idOrSlug, nil, &out); err != nil {
			return Mod{}, err
		}
		return out.Data.mod(), nil
	}
	q := url.Values{"gameId": {strconv.Itoa(gameID)}, "slug": {idOrSlug}}
	var out struct{ Data []apiMod }
	if err := c.do(ctx, http.MethodGet, "/v1/mods/search?"+q.Encode(), nil, &out); err != nil {
		return Mod{}, err
	}
	first, second := classMods, classPlugins
	if plugins {
		first, second = classPlugins, classMods
	}
	for _, class := range []int{first, second} {
		for _, m := range out.Data {
			if strings.EqualFold(m.Slug, idOrSlug) && m.ClassID == class {
				return m.mod(), nil
			}
		}
	}
	return Mod{}, ErrNotFound
}

// Mods reads several projects at once.
func (c *Client) Mods(ctx context.Context, ids []int64) ([]Mod, error) {
	mods := make([]Mod, 0, len(ids))
	for chunk := range slices.Chunk(ids, batch) {
		var out struct{ Data []apiMod }
		if err := c.do(ctx, http.MethodPost, "/v1/mods", map[string]any{"modIds": chunk}, &out); err != nil {
			return nil, err
		}
		for _, m := range out.Data {
			mods = append(mods, m.mod())
		}
	}
	return mods, nil
}

// Files lists a project's files for a loader and Minecraft version, newest first.
func (c *Client) Files(ctx context.Context, modID int64, loader, mc string) ([]File, error) {
	q := url.Values{"pageSize": {"50"}}
	if loader != "" {
		q.Set("modLoaderType", loaderType(loader))
	}
	if mc != "" {
		q.Set("gameVersion", mc)
	}
	var out struct{ Data []apiFile }
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/mods/%d/files?%s", modID, q.Encode()), nil, &out); err != nil {
		return nil, err
	}
	files := make([]File, 0, len(out.Data))
	for _, f := range out.Data {
		files = append(files, f.file())
	}
	return files, nil
}

// File reads one file of a project.
func (c *Client) File(ctx context.Context, modID, fileID int64) (File, error) {
	var out struct{ Data apiFile }
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/mods/%d/files/%d", modID, fileID), nil, &out); err != nil {
		return File{}, err
	}
	return out.Data.file(), nil
}

// FilesByIDs reads several files at once, of any project; unknown ones are absent.
func (c *Client) FilesByIDs(ctx context.Context, ids []int64) ([]File, error) {
	files := make([]File, 0, len(ids))
	for chunk := range slices.Chunk(ids, batch) {
		var out struct{ Data []apiFile }
		if err := c.do(ctx, http.MethodPost, "/v1/mods/files", map[string]any{"fileIds": chunk}, &out); err != nil {
			return nil, err
		}
		for _, f := range out.Data {
			files = append(files, f.file())
		}
	}
	return files, nil
}

// ByFingerprints finds the files with these fingerprints; unknown ones are absent.
func (c *Client) ByFingerprints(ctx context.Context, fps []uint32) (map[uint32]File, error) {
	got := map[uint32]File{}
	for chunk := range slices.Chunk(fps, batch) {
		var out struct {
			Data struct {
				ExactMatches []struct {
					File apiFile `json:"file"`
				} `json:"exactMatches"`
			} `json:"data"`
		}
		if err := c.do(ctx, http.MethodPost, "/v1/fingerprints/"+strconv.Itoa(gameID), map[string]any{"fingerprints": chunk}, &out); err != nil {
			return nil, err
		}
		for _, m := range out.Data.ExactMatches {
			got[m.File.FileFingerprint] = m.File.file()
		}
	}
	return got, nil
}

// do sends one request (retried once on a network error, a 429 or a 5xx)
// and decodes the answer into out.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	if c.Key == "" {
		return ErrKeyMissing
	}
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		raw, wait, err := c.once(ctx, method, path, body)
		if err == nil {
			if out == nil {
				return nil
			}
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("%w: bad answer", ErrUnavailable)
			}
			return nil
		}
		if !errors.Is(err, ErrUnavailable) {
			return err
		}
		last = err
		if attempt == 0 {
			select {
			case <-ctx.Done():
				return fmt.Errorf("%w: %s", ErrUnavailable, "canceled")
			case <-time.After(wait):
			}
		}
	}
	return last
}

// once sends the request; a retryable failure is ErrUnavailable with the wait before retrying.
func (c *Client) once(ctx context.Context, method, path string, body []byte) ([]byte, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("%w: bad request", ErrUnavailable)
	}
	req.Header.Set("x-api-key", c.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		// Never the Go error text: it holds the URL.
		return nil, defaultWait / 5, fmt.Errorf("%w: %s", ErrUnavailable, reason(err))
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized:
		return nil, 0, ErrKeyRefused
	case resp.StatusCode == http.StatusNotFound:
		return nil, 0, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, retryAfter(resp.Header.Get("Retry-After")), fmt.Errorf("%w: http_429", ErrUnavailable)
	case resp.StatusCode != http.StatusOK:
		return nil, defaultWait / 5, fmt.Errorf("%w: http_%d", ErrUnavailable, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, defaultWait / 5, fmt.Errorf("%w: %s", ErrUnavailable, reason(err))
	}
	return raw, 0, nil
}

func retryAfter(h string) time.Duration {
	if s, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && s >= 0 {
		return min(time.Duration(s)*time.Second, maxRetryAfter)
	}
	return defaultWait
}

// reason reduces a network error to its cause, without the URL.
func reason(err error) string {
	s := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(s, "timeout"):
		return "timeout"
	case strings.Contains(s, "no such host"):
		return "dns"
	case strings.Contains(s, "connection refused"):
		return "refused"
	case strings.Contains(s, "tls") || strings.Contains(s, "x509"):
		return "tls"
	}
	return "network"
}
