package mcversions

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Public version lists of the mod and plugin loaders.
const (
	DefaultPaperURL    = "https://fill.papermc.io/v3/projects/paper"
	DefaultFabricURL   = "https://meta.fabricmc.net/v2/versions/game"
	DefaultNeoForgeURL = "https://maven.neoforged.net/releases/net/neoforged/neoforge/maven-metadata.xml"
)

// ErrUnknownType is returned for a server type Warden does not run.
var ErrUnknownType = errors.New("mcversions: unknown server type")

// ServerTypes are the server types Warden can create.
var ServerTypes = []string{"vanilla", "paper", "fabric", "neoforge"}

type loaderCache struct {
	versions map[string]bool
	at       time.Time
}

// ListFor returns the versions a server type supports, newest first. Paper,
// Fabric and NeoForge only offer stable versions (no snapshots, betas or
// release candidates) that are also in Mojang's manifest.
func (c *Catalog) ListFor(ctx context.Context, serverType string, includeSnapshots bool) (string, []Version, error) {
	if serverType == "vanilla" {
		return c.List(ctx, includeSnapshots)
	}
	supported, err := c.loaderVersions(ctx, serverType)
	if err != nil {
		return "", nil, err
	}
	_, all, err := c.List(ctx, false)
	if err != nil {
		return "", nil, err
	}
	out := make([]Version, 0, len(all))
	for _, v := range all {
		if supported[v.ID] {
			out = append(out, v)
		}
	}
	latest := ""
	if len(out) > 0 {
		latest = out[0].ID
	}
	return latest, out, nil
}

func (c *Catalog) loaderVersions(ctx context.Context, serverType string) (map[string]bool, error) {
	var url string
	var parse func([]byte) (map[string]bool, error)
	switch serverType {
	case "paper":
		url, parse = or(c.PaperURL, DefaultPaperURL), parsePaper
	case "fabric":
		url, parse = or(c.FabricURL, DefaultFabricURL), parseFabric
	case "neoforge":
		url, parse = or(c.NeoForgeURL, DefaultNeoForgeURL), parseNeoForge
	default:
		return nil, ErrUnknownType
	}
	c.mu.Lock()
	cached, ok := c.loaders[serverType]
	c.mu.Unlock()
	if ok && c.now().Sub(cached.at) < manifestTTL {
		return cached.versions, nil
	}
	b, err := c.fetchBytes(ctx, url)
	if err != nil {
		return nil, &FetchError{Err: err}
	}
	versions, err := parse(b)
	if err != nil {
		return nil, &FetchError{Err: err}
	}
	c.mu.Lock()
	if c.loaders == nil {
		c.loaders = map[string]loaderCache{}
	}
	c.loaders[serverType] = loaderCache{versions: versions, at: c.now()}
	c.mu.Unlock()
	return versions, nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// parsePaper reads Fill v3: {"versions": {"26.3": ["26.3", "26.3-rc-3"], ...}}.
func parsePaper(b []byte) (map[string]bool, error) {
	var doc struct {
		Versions map[string][]string `json:"versions"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, family := range doc.Versions {
		for _, v := range family {
			if !strings.Contains(v, "-") {
				out[v] = true
			}
		}
	}
	return out, nil
}

// parseFabric reads [{"version": "26.3", "stable": true}, ...].
func parseFabric(b []byte) (map[string]bool, error) {
	var doc []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, v := range doc {
		if v.Stable {
			out[v.Version] = true
		}
	}
	return out, nil
}

// parseNeoForge reads the Maven metadata and keeps the Minecraft versions
// that have at least one non-beta NeoForge build.
func parseNeoForge(b []byte) (map[string]bool, error) {
	var doc struct {
		Versions []string `xml:"versioning>versions>version"`
	}
	if err := xml.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, v := range doc.Versions {
		if mc, ok := NeoForgeToMC(v); ok {
			out[mc] = true
		}
	}
	return out, nil
}

// NeoForgeToMC maps a stable NeoForge version to its Minecraft version:
// year-based "26.3.0.119" → "26.3", "26.1.2.130" → "26.1.2"; older
// "21.1.252" → "1.21.1", "21.0.167" → "1.21". Betas and alphas return false.
func NeoForgeToMC(v string) (string, bool) {
	if strings.Contains(v, "-") {
		return "", false
	}
	parts := strings.Split(v, ".")
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return "", false
		}
		nums[i] = n
	}
	switch {
	case len(nums) == 4 && nums[0] >= 26:
		if nums[2] == 0 {
			return strconv.Itoa(nums[0]) + "." + strconv.Itoa(nums[1]), true
		}
		return parts[0] + "." + parts[1] + "." + parts[2], true
	case len(nums) == 3 && nums[0] < 26:
		if nums[1] == 0 {
			return "1." + parts[0], true
		}
		return "1." + parts[0] + "." + parts[1], true
	}
	return "", false
}
