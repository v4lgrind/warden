// Package mcversions reads Mojang's official version manifest: which Minecraft
// versions exist, and which Java each one needs (hence which itzg image tag).
package mcversions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

// DefaultBaseURL is Mojang's metadata host.
const DefaultBaseURL = "https://piston-meta.mojang.com"

const manifestTTL = time.Hour

// ErrUnknownVersion is returned for an id absent from the manifest.
var ErrUnknownVersion = errors.New("mcversions: unknown version")

// FetchError wraps a failure to reach or read Mojang's metadata.
type FetchError struct{ Err error }

func (e *FetchError) Error() string { return "mcversions: " + e.Err.Error() }
func (e *FetchError) Unwrap() error { return e.Err }

// CatalogError marks the error as "version catalog unavailable" for the API.
func (e *FetchError) CatalogError() bool { return true }

// Version is one Minecraft version.
type Version struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"` // "release" or "snapshot"
	ReleaseTime time.Time `json:"releaseTime"`
	url         string
}

// Catalog fetches and caches the manifest and per-version metadata.
type Catalog struct {
	BaseURL string
	HTTP    *http.Client
	Now     func() time.Time
	// Loader version lists; empty means the public defaults.
	PaperURL, FabricURL, NeoForgeURL string

	mu        sync.Mutex
	fetchedAt time.Time
	latest    string
	versions  []Version // newest first, releases and snapshots only
	java      map[string]int
	loaders   map[string]loaderCache
}

type manifest struct {
	Latest struct {
		Release string `json:"release"`
	} `json:"latest"`
	Versions []struct {
		ID          string    `json:"id"`
		Type        string    `json:"type"`
		URL         string    `json:"url"`
		ReleaseTime time.Time `json:"releaseTime"`
	} `json:"versions"`
}

func (c *Catalog) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Catalog) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (c *Catalog) getJSON(ctx context.Context, url string, v any) error {
	if err := c.fetch(ctx, url, v); err != nil {
		return &FetchError{Err: err}
	}
	return nil
}

func (c *Catalog) fetch(ctx context.Context, url string, v any) error {
	b, err := c.fetchBytes(ctx, url)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (c *Catalog) fetchBytes(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "warden")
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

// refresh loads the manifest when the cache is empty or older than an hour.
// The caller holds c.mu.
func (c *Catalog) refresh(ctx context.Context) error {
	if c.versions != nil && c.now().Sub(c.fetchedAt) < manifestTTL {
		return nil
	}
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	var m manifest
	if err := c.getJSON(ctx, base+"/mc/game/version_manifest_v2.json", &m); err != nil {
		return err
	}
	vs := make([]Version, 0, len(m.Versions))
	for _, v := range m.Versions {
		if v.Type == "release" || v.Type == "snapshot" {
			vs = append(vs, Version{ID: v.ID, Type: v.Type, ReleaseTime: v.ReleaseTime, url: v.URL})
		}
	}
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].ReleaseTime.After(vs[j].ReleaseTime) })
	c.latest, c.versions, c.fetchedAt = m.Latest.Release, vs, c.now()
	return nil
}

// List returns the latest release id and the versions, newest first.
// Snapshots are included only when asked.
func (c *Catalog) List(ctx context.Context, includeSnapshots bool) (string, []Version, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.refresh(ctx); err != nil {
		return "", nil, err
	}
	out := make([]Version, 0, len(c.versions))
	for _, v := range c.versions {
		if v.Type == "release" || includeSnapshots {
			out = append(out, v)
		}
	}
	return c.latest, out, nil
}

// JavaMajor returns the Java major version a Minecraft version requires.
func (c *Catalog) JavaMajor(ctx context.Context, id string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if j, ok := c.java[id]; ok {
		return j, nil
	}
	if err := c.refresh(ctx); err != nil {
		return 0, err
	}
	var url string
	for _, v := range c.versions {
		if v.ID == id {
			url = v.url
		}
	}
	if url == "" {
		return 0, ErrUnknownVersion
	}
	var meta struct {
		JavaVersion struct {
			MajorVersion int `json:"majorVersion"`
		} `json:"javaVersion"`
	}
	if err := c.getJSON(ctx, url, &meta); err != nil {
		return 0, err
	}
	major := meta.JavaVersion.MajorVersion
	if major == 0 {
		major = 8 // very old versions predate the field and run on Java 8
	}
	if c.java == nil {
		c.java = map[string]int{}
	}
	c.java[id] = major
	return major, nil
}

// imageJava lists the Java versions published as itzg/minecraft-server tags.
var imageJava = []int{8, 11, 16, 17, 21, 24, 25}

// ImageFor returns the itzg image for a Java major version: the smallest
// published Java at least as new, or "latest" beyond the newest tag.
func ImageFor(javaMajor int) string {
	for _, j := range imageJava {
		if j >= javaMajor {
			return fmt.Sprintf("itzg/minecraft-server:java%d", j)
		}
	}
	return "itzg/minecraft-server:latest"
}
