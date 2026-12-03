// Package mojang resolves Minecraft player names to UUIDs.
package mojang

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is Mojang's public profile API.
const DefaultBaseURL = "https://api.mojang.com"

const cacheTTL = 24 * time.Hour

var (
	ErrNotFound    = errors.New("mojang: no such player")
	ErrUnavailable = errors.New("mojang: service unavailable")
)

// Client looks up online-mode UUIDs, with a 24 h cache.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Now     func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	uuid, name string
	at         time.Time
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Lookup returns the dashed UUID and the canonical spelling of a player name.
func (c *Client) Lookup(ctx context.Context, name string) (string, string, error) {
	key := strings.ToLower(name)
	c.mu.Lock()
	if e, ok := c.cache[key]; ok && c.now().Sub(e.at) < cacheTTL {
		c.mu.Unlock()
		return e.uuid, e.name, nil
	}
	c.mu.Unlock()

	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/users/profiles/minecraft/"+url.PathEscape(name), nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "warden")
	resp, err := hc.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusNoContent:
		return "", "", ErrNotFound
	default:
		return "", "", fmt.Errorf("%w: %s", ErrUnavailable, resp.Status)
	}
	var p struct{ ID, Name string }
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil || len(p.ID) != 32 {
		return "", "", fmt.Errorf("%w: bad profile", ErrUnavailable)
	}
	uuid := p.ID[0:8] + "-" + p.ID[8:12] + "-" + p.ID[12:16] + "-" + p.ID[16:20] + "-" + p.ID[20:32]
	c.mu.Lock()
	if c.cache == nil {
		c.cache = map[string]cached{}
	}
	c.cache[key] = cached{uuid: uuid, name: p.Name, at: c.now()}
	c.mu.Unlock()
	return uuid, p.Name, nil
}

// OfflineUUID is the UUID an offline-mode server gives a player: Java's
// UUID.nameUUIDFromBytes("OfflinePlayer:" + name), a version-3 (MD5) UUID.
func OfflineUUID(name string) string {
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	sum[6] = sum[6]&0x0f | 0x30
	sum[8] = sum[8]&0x3f | 0x80
	h := hex.EncodeToString(sum[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}
