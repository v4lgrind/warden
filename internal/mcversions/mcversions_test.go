package mcversions_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"warden/internal/mcversions"
)

type fixture struct {
	srv          *httptest.Server
	manifestHits atomic.Int32
	versionHits  atomic.Int32
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/mc/game/version_manifest_v2.json":
			f.manifestHits.Add(1)
			b, _ := os.ReadFile("testdata/manifest.json")
			_, _ = w.Write([]byte(strings.ReplaceAll(string(b), "BASE", f.srv.URL)))
		case strings.HasPrefix(r.URL.Path, "/v1/"):
			f.versionHits.Add(1)
			b, err := os.ReadFile("testdata/" + strings.TrimPrefix(r.URL.Path, "/v1/"))
			if err != nil {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func catalog(f *fixture, c *clock) *mcversions.Catalog {
	return &mcversions.Catalog{BaseURL: f.srv.URL, HTTP: f.srv.Client(), Now: c.now}
}

func ids(vs []mcversions.Version) string {
	var s []string
	for _, v := range vs {
		s = append(s, v.ID)
	}
	return strings.Join(s, ",")
}

func TestCatalogListReleasesOnly(t *testing.T) {
	f := newFixture(t)
	latest, vs, err := catalog(f, &clock{time.Now()}).List(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if latest != "26.3" || ids(vs) != "26.3,1.21.10,1.16.5" {
		t.Fatalf("latest=%s versions=%s", latest, ids(vs))
	}
}

func TestCatalogListWithSnapshots(t *testing.T) {
	f := newFixture(t)
	_, vs, err := catalog(f, &clock{time.Now()}).List(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if ids(vs) != "26.4-pre-3,26.3,1.21.10,1.16.5" || vs[0].Type != "snapshot" {
		t.Fatalf("versions=%s", ids(vs))
	}
}

func TestCatalogCachesOneHour(t *testing.T) {
	f := newFixture(t)
	c := &clock{time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	cat := catalog(f, c)
	for range 3 {
		if _, _, err := cat.List(context.Background(), false); err != nil {
			t.Fatal(err)
		}
	}
	if f.manifestHits.Load() != 1 {
		t.Fatalf("manifest fetched %d times", f.manifestHits.Load())
	}
	c.t = c.t.Add(61 * time.Minute)
	_, _, _ = cat.List(context.Background(), false)
	if f.manifestHits.Load() != 2 {
		t.Fatalf("manifest not refreshed after 1h: %d", f.manifestHits.Load())
	}
}

func TestJavaMajorAndImageFor(t *testing.T) {
	f := newFixture(t)
	cat := catalog(f, &clock{time.Now()})
	for id, want := range map[string]int{"26.3": 25, "1.21.10": 21, "1.16.5": 8} {
		got, err := cat.JavaMajor(context.Background(), id)
		if err != nil || got != want {
			t.Fatalf("%s: %d %v", id, got, err)
		}
	}
	_, _ = cat.JavaMajor(context.Background(), "26.3")
	if f.versionHits.Load() != 3 {
		t.Fatalf("version JSON not cached: %d fetches", f.versionHits.Load())
	}
	if _, err := cat.JavaMajor(context.Background(), "9.9.9"); !errors.Is(err, mcversions.ErrUnknownVersion) {
		t.Fatalf("err = %v", err)
	}
	for major, want := range map[int]string{
		25: "itzg/minecraft-server:java25", 21: "itzg/minecraft-server:java21", 8: "itzg/minecraft-server:java8",
		22: "itzg/minecraft-server:java24", 12: "itzg/minecraft-server:java16", 30: "itzg/minecraft-server:latest",
	} {
		if got := mcversions.ImageFor(major); got != want {
			t.Fatalf("ImageFor(%d) = %s, want %s", major, got, want)
		}
	}
}
