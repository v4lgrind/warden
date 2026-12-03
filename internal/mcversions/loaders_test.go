package mcversions_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"warden/internal/mcversions"
)

func TestNeoForgeToMC(t *testing.T) {
	for in, want := range map[string]string{
		"21.1.252": "1.21.1", "21.0.167": "1.21", "20.4.237": "1.20.4", "20.2.88": "1.20.2",
		"26.3.0.119": "26.3", "26.1.2.130": "26.1.2", "21.11.17": "1.21.11",
	} {
		if got, ok := mcversions.NeoForgeToMC(in); !ok || got != want {
			t.Errorf("NeoForgeToMC(%s) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"21.4.0-beta", "26.1.0.5-beta", "20.2.3-beta", "garbage"} {
		if _, ok := mcversions.NeoForgeToMC(in); ok {
			t.Errorf("NeoForgeToMC(%s) accepted", in)
		}
	}
}

// loaderFixture serves the Mojang manifest plus the real Paper, Fabric and NeoForge answers.
func loaderFixture(t *testing.T, mojangVersions string) (*mcversions.Catalog, *bool) {
	t.Helper()
	down := new(bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if *down && r.URL.Path != "/mc/game/version_manifest_v2.json" {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		file := map[string]string{
			"/paper":    "testdata/paper.json",
			"/fabric":   "testdata/fabric-game.json",
			"/neoforge": "testdata/neoforge-metadata.xml",
		}[r.URL.Path]
		if r.URL.Path == "/mc/game/version_manifest_v2.json" {
			_, _ = w.Write([]byte(`{"latest":{"release":"26.3","snapshot":"26.4-pre-3"},"versions":[` + mojangVersions + `]}`))
			return
		}
		b, err := os.ReadFile(file)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return &mcversions.Catalog{
		BaseURL: srv.URL, HTTP: srv.Client(),
		PaperURL: srv.URL + "/paper", FabricURL: srv.URL + "/fabric", NeoForgeURL: srv.URL + "/neoforge",
	}, down
}

const mojang = `{"id":"26.4-pre-3","type":"snapshot","url":"x","releaseTime":"2026-11-20T10:00:00Z"},
{"id":"26.3","type":"release","url":"x","releaseTime":"2026-09-15T10:00:00Z"},
{"id":"26.2","type":"release","url":"x","releaseTime":"2026-06-15T10:00:00Z"},
{"id":"1.21.11","type":"release","url":"x","releaseTime":"2025-12-01T10:00:00Z"},
{"id":"1.21.1","type":"release","url":"x","releaseTime":"2024-08-08T10:00:00Z"},
{"id":"1.20.4","type":"release","url":"x","releaseTime":"2023-12-07T10:00:00Z"}`

func idList(vs []mcversions.Version) []string {
	var out []string
	for _, v := range vs {
		out = append(out, v.ID)
	}
	return out
}

func TestListForPaperExcludesRC(t *testing.T) {
	cat, _ := loaderFixture(t, mojang)
	latest, vs, err := cat.ListFor(context.Background(), "paper", false)
	if err != nil {
		t.Fatal(err)
	}
	if latest != "26.3" || !slices.Contains(idList(vs), "26.2") {
		t.Fatalf("latest=%s versions=%v", latest, idList(vs))
	}
	for _, v := range idList(vs) {
		if strings.Contains(v, "-") {
			t.Fatalf("pre-release %s listed", v)
		}
	}
}

func TestListForFabricStableOnly(t *testing.T) {
	cat, _ := loaderFixture(t, mojang)
	_, vs, err := cat.ListFor(context.Background(), "fabric", true)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(idList(vs), "26.4-pre-3") || !slices.Contains(idList(vs), "26.3") {
		t.Fatalf("versions=%v", idList(vs))
	}
}

func TestListForNeoForgeNonBetaOnly(t *testing.T) {
	cat, _ := loaderFixture(t, mojang)
	_, vs, err := cat.ListFor(context.Background(), "neoforge", false)
	if err != nil {
		t.Fatal(err)
	}
	got := idList(vs)
	for _, want := range []string{"26.3", "1.21.1", "1.20.4"} {
		if !slices.Contains(got, want) {
			t.Errorf("missing %s in %v", want, got)
		}
	}
}

func TestListForVanillaUnchanged(t *testing.T) {
	cat, _ := loaderFixture(t, mojang)
	_, vs, err := cat.ListFor(context.Background(), "vanilla", true)
	if err != nil || len(vs) != 6 {
		t.Fatalf("%v %v", idList(vs), err)
	}
}

func TestListForUnknownTypeAndOutage(t *testing.T) {
	cat, down := loaderFixture(t, mojang)
	if _, _, err := cat.ListFor(context.Background(), "spigot", false); !errors.Is(err, mcversions.ErrUnknownType) {
		t.Fatalf("err = %v", err)
	}
	*down = true
	_, _, err := cat.ListFor(context.Background(), "paper", false)
	var fe *mcversions.FetchError
	if !errors.As(err, &fe) {
		t.Fatalf("err = %v, want FetchError", err)
	}
}

func TestLoaderListsAreCached(t *testing.T) {
	cat, down := loaderFixture(t, mojang)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	cat.Now = func() time.Time { return now }
	if _, _, err := cat.ListFor(context.Background(), "fabric", false); err != nil {
		t.Fatal(err)
	}
	*down = true
	if _, _, err := cat.ListFor(context.Background(), "fabric", false); err != nil {
		t.Fatalf("cache not used: %v", err)
	}
	now = now.Add(61 * time.Minute)
	if _, _, err := cat.ListFor(context.Background(), "fabric", false); err == nil {
		t.Fatal("cache not refreshed after an hour")
	}
}
