package curseforge_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"warden/internal/curseforge"
)

const testKey = "$2a$10$testkeyWithDollars"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type fake struct {
	srv    *httptest.Server
	last   atomic.Pointer[http.Request]
	body   atomic.Pointer[[]byte]
	calls  atomic.Int32
	status atomic.Int32 // forced status (0: normal)
	fails  atomic.Int32 // number of 429 answers before the normal one
}

func newFake(t *testing.T) (*fake, *curseforge.Client) {
	t.Helper()
	f := &fake{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		f.last.Store(r)
		b, _ := io.ReadAll(r.Body)
		f.body.Store(&b)
		if r.Header.Get("x-api-key") != testKey {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if s := f.status.Load(); s != 0 {
			w.WriteHeader(int(s))
			return
		}
		if f.fails.Load() > 0 {
			f.fails.Add(-1)
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		switch r.URL.Path {
		case "/v1/games/432":
			_, _ = w.Write([]byte(`{"data":{"id":432,"name":"Minecraft"}}`))
		case "/v1/mods/search":
			if r.URL.Query().Get("slug") == "nope" {
				_, _ = w.Write([]byte(`{"data":[]}`))
				return
			}
			if r.URL.Query().Get("slug") == "clumps" {
				// The real answer: a Bukkit plugin shares the slug of the mod, and comes first.
				_, _ = w.Write([]byte(`{"data":[{"id":1133055,"slug":"clumps","classId":5,"name":"Clumps Plugin"},` +
					`{"id":256717,"slug":"clumps","classId":6,"name":"Clumps"}]}`))
				return
			}
			_, _ = w.Write(fixture(t, "search.json"))
		case "/v1/mods/531761":
			_, _ = w.Write(fixture(t, "mod.json"))
		case "/v1/mods/245755/files":
			_, _ = w.Write(fixture(t, "files.json"))
		case "/v1/fingerprints/432":
			_, _ = w.Write(fixture(t, "fingerprints.json"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f, &curseforge.Client{BaseURL: f.srv.URL, Key: testKey}
}

func TestFingerprintKnownVectors(t *testing.T) {
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	// Reference values, checked against CurseForge's fileFingerprint on real jars.
	for in, want := range map[string]uint32{
		"": 1540447798, "a": 626045324, "ab": 1692487918, "abc": 1621425345, "abcd": 3376380438,
		"hello world": 2824650221, "hello\tworld\r\n": 2824650221, string(all): 2094645347,
	} {
		got, err := curseforge.Fingerprint(strings.NewReader(in))
		if err != nil || got != want {
			t.Errorf("Fingerprint(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func TestSearchQuery(t *testing.T) {
	f, c := newFake(t)
	mods, err := c.Search(context.Background(), "waystones", "fabric", "26.3", false, 2)
	if err != nil {
		t.Fatal(err)
	}
	q := f.last.Load().URL.Query()
	for k, v := range map[string]string{"gameId": "432", "classId": "6", "modLoaderType": "4", "gameVersion": "26.3",
		"searchFilter": "waystones", "sortField": "2", "sortOrder": "desc", "pageSize": "2"} {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
	if len(mods) != 2 || mods[0].Slug != "waystones" || mods[0].ID != 245755 || mods[0].PageURL == "" || !mods[0].AllowDistribution {
		t.Fatalf("mods = %+v", mods)
	}
	if _, err := c.Search(context.Background(), "x", "", "26.3", true, 5); err != nil {
		t.Fatal(err)
	}
	if q := f.last.Load().URL.Query(); q.Get("classId") != "5" || q.Get("modLoaderType") != "0" {
		t.Fatalf("plugins query = %v", q)
	}
	if _, err := c.Search(context.Background(), "x", "neoforge", "26.3", false, 5); err != nil {
		t.Fatal(err)
	}
	if q := f.last.Load().URL.Query(); q.Get("modLoaderType") != "6" {
		t.Fatalf("neoforge query = %v", q)
	}
}

func TestModByID(t *testing.T) {
	_, c := newFake(t)
	m, err := c.Mod(context.Background(), "531761")
	if err != nil || m.Slug != "balm" || m.PageURL != "https://www.curseforge.com/minecraft/mc-mods/balm" || m.LogoURL == "" || m.ClassID != 6 {
		t.Fatalf("mod = %+v, %v", m, err)
	}
}

// A slug can name a mod and a Bukkit plugin: the server's kind picks the class.
func TestModBySlugPicksTheClass(t *testing.T) {
	_, c := newFake(t)
	m, err := c.Mod(context.Background(), "clumps")
	if err != nil || m.ID != 256717 {
		t.Fatalf("mod = %+v, %v (want the mod, not the plugin)", m, err)
	}
	p, err := c.ModFor(context.Background(), "clumps", true)
	if err != nil || p.ID != 1133055 {
		t.Fatalf("plugin = %+v, %v", p, err)
	}
	if m, err := c.ModFor(context.Background(), "waystones", true); err != nil || m.ID != 245755 {
		t.Fatalf("a mod asked as a plugin falls back to the mod: %+v, %v", m, err)
	}
}

func TestFilesParsesRequiredDeps(t *testing.T) {
	f, c := newFake(t)
	files, err := c.Files(context.Background(), 245755, "fabric", "26.3")
	if err != nil {
		t.Fatal(err)
	}
	if q := f.last.Load().URL.Query(); q.Get("gameVersion") != "26.3" || q.Get("modLoaderType") != "4" {
		t.Fatalf("query = %v", q)
	}
	if len(files) != 3 {
		t.Fatalf("files = %d", len(files))
	}
	first := files[0]
	if first.ID != 10031505 || first.ModID != 245755 || first.FileName != "waystones-fabric-26.3-26.3.0.4.jar" ||
		first.ReleaseType != 1 || !first.Available || first.Fingerprint != 4288084198 || first.Date.IsZero() {
		t.Fatalf("first = %+v", first)
	}
	if len(first.RequiredDeps) != 3 {
		t.Fatalf("required deps = %v (the optional one must be dropped)", first.RequiredDeps)
	}
	for _, d := range first.RequiredDeps {
		if d == 999 {
			t.Fatal("optional dependency kept")
		}
	}
}

func TestByFingerprints(t *testing.T) {
	f, c := newFake(t)
	got, err := c.ByFingerprints(context.Background(), []uint32{712361016, 4288084198, 12345})
	if err != nil {
		t.Fatal(err)
	}
	var sent struct{ Fingerprints []uint32 }
	_ = json.Unmarshal(*f.body.Load(), &sent)
	if f.last.Load().Method != http.MethodPost || len(sent.Fingerprints) != 3 {
		t.Fatalf("request = %s %s", f.last.Load().Method, *f.body.Load())
	}
	if len(got) != 2 || got[4288084198].ModID != 245755 || got[712361016].FileName != "balm-fabric-26.3-26.3.0.2.jar" {
		t.Fatalf("matches = %+v", got)
	}
	if _, ok := got[12345]; ok {
		t.Fatal("unmatched fingerprint returned")
	}
}

func TestKeyHeaderAndNeverInErrors(t *testing.T) {
	f, c := newFake(t)
	if err := c.Test(context.Background()); err != nil {
		t.Fatalf("Test with the right key: %v", err)
	}
	bad := &curseforge.Client{BaseURL: f.srv.URL, Key: "$2a$10$wrongkeySECRET"}
	err := bad.Test(context.Background())
	if !errors.Is(err, curseforge.ErrKeyRefused) {
		t.Fatalf("err = %v, want ErrKeyRefused", err)
	}
	if strings.Contains(err.Error(), "wrongkeySECRET") || strings.Contains(err.Error(), f.srv.URL) {
		t.Fatalf("error leaks the key or the URL: %v", err)
	}
	closed := &curseforge.Client{BaseURL: "http://127.0.0.1:1", Key: "$2a$10$closedSECRET"}
	err = closed.Test(context.Background())
	if !errors.Is(err, curseforge.ErrUnavailable) || strings.Contains(err.Error(), "closedSECRET") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("unreachable error = %v", err)
	}
}

func TestMissingKeyNoCall(t *testing.T) {
	f, c := newFake(t)
	c.Key = ""
	if _, err := c.Search(context.Background(), "x", "fabric", "26.3", false, 5); !errors.Is(err, curseforge.ErrKeyMissing) {
		t.Fatalf("err = %v", err)
	}
	if f.calls.Load() != 0 {
		t.Fatal("a call was made without a key")
	}
}

func TestRetryOn429(t *testing.T) {
	f, c := newFake(t)
	f.fails.Store(1)
	if err := c.Test(context.Background()); err != nil {
		t.Fatalf("one 429 then OK: %v", err)
	}
	f.fails.Store(2)
	if err := c.Test(context.Background()); !errors.Is(err, curseforge.ErrUnavailable) {
		t.Fatalf("two 429: %v", err)
	}
	f.status.Store(http.StatusInternalServerError)
	if err := c.Test(context.Background()); !errors.Is(err, curseforge.ErrUnavailable) {
		t.Fatalf("500: %v", err)
	}
}

// TestRealCurseForge runs against the real API with the key in
// WARDEN_TEST_CURSEFORGE_API_KEY (never in CI, never printed).
func TestRealCurseForge(t *testing.T) {
	key := os.Getenv("WARDEN_TEST_CURSEFORGE_API_KEY")
	if key == "" {
		t.Skip("WARDEN_TEST_CURSEFORGE_API_KEY not set")
	}
	c := &curseforge.Client{BaseURL: "https://api.curseforge.com", Key: key}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.Test(ctx); err != nil {
		t.Fatalf("Test: %v", err)
	}
	mods, err := c.Search(ctx, "jei", "fabric", "26.3", false, 5)
	if err != nil || len(mods) == 0 {
		t.Fatalf("search jei: %d, %v", len(mods), err)
	}
	if _, err := curseforge.Fingerprint(strings.NewReader("not a jar")); err != nil {
		t.Fatal(err)
	}
}

func TestSearchPacksAndPackBySlug(t *testing.T) {
	f, c := newFake(t)
	if _, err := c.SearchPacks(context.Background(), "all the mods", 7); err != nil {
		t.Fatal(err)
	}
	q := f.last.Load().URL.Query()
	if q.Get("classId") != "4471" || q.Get("searchFilter") != "all the mods" || q.Get("pageSize") != "7" || q.Get("modLoaderType") != "" {
		t.Fatalf("query = %v", q)
	}
	if _, err := c.Pack(context.Background(), "atm10"); err != nil {
		t.Fatal(err)
	}
	if q := f.last.Load().URL.Query(); q.Get("classId") != "4471" || q.Get("slug") != "atm10" {
		t.Fatalf("query = %v", q)
	}
	if _, err := c.Pack(context.Background(), "nope"); !errors.Is(err, curseforge.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}

// A big pack asks for hundreds of mods: one answer for all of them passed the
// read cap (4 MiB for Homestead's 358 mods) and came back cut, so ids go in batches.
func TestBatchedRequests(t *testing.T) {
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ModIDs, FileIDs []int64
			Fingerprints    []uint32
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		var out []string
		switch r.URL.Path {
		case "/v1/mods":
			for _, id := range in.ModIDs {
				out = append(out, fmt.Sprintf(`{"id":%d}`, id))
			}
			sizes = append(sizes, len(in.ModIDs))
		case "/v1/mods/files":
			for _, id := range in.FileIDs {
				out = append(out, fmt.Sprintf(`{"id":%d}`, id))
			}
			sizes = append(sizes, len(in.FileIDs))
		case "/v1/fingerprints/432":
			for _, fp := range in.Fingerprints {
				out = append(out, fmt.Sprintf(`{"file":{"id":%d,"fileFingerprint":%d}}`, fp, fp))
			}
			sizes = append(sizes, len(in.Fingerprints))
			_, _ = fmt.Fprintf(w, `{"data":{"exactMatches":[%s]}}`, strings.Join(out, ","))
			return
		}
		_, _ = fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(out, ","))
	}))
	t.Cleanup(srv.Close)
	c := &curseforge.Client{BaseURL: srv.URL, Key: testKey}
	ctx := context.Background()
	ids := make([]int64, 250)
	fps := make([]uint32, 250)
	for i := range ids {
		ids[i], fps[i] = int64(i+1), uint32(i+1)
	}
	mods, err := c.Mods(ctx, ids)
	if err != nil || len(mods) != 250 || mods[249].ID != 250 {
		t.Fatalf("mods = %d, %v", len(mods), err)
	}
	files, err := c.FilesByIDs(ctx, ids)
	if err != nil || len(files) != 250 || files[249].ID != 250 {
		t.Fatalf("files = %d, %v", len(files), err)
	}
	byFP, err := c.ByFingerprints(ctx, fps)
	if err != nil || len(byFP) != 250 || byFP[250].ID != 250 {
		t.Fatalf("fingerprints = %d, %v", len(byFP), err)
	}
	if want := []int{100, 100, 50, 100, 100, 50, 100, 100, 50}; !slices.Equal(sizes, want) {
		t.Fatalf("batch sizes = %v, want %v", sizes, want)
	}
}
