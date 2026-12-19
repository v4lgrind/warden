package fakemodrinth_test

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // Modrinth names files by SHA-1
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"warden/internal/fakemodrinth"
	"warden/internal/modmeta"
	"warden/internal/modrinth"
)

// The fake answers Warden's own Modrinth client: if a route or a field drifts
// from what Warden reads, this fails before an e2e run does.
func TestWardenClientReadsTheFake(t *testing.T) {
	srv := httptest.NewServer(fakemodrinth.Default().Handler())
	t.Cleanup(srv.Close)
	c := &modrinth.Client{BaseURL: srv.URL, HTTP: srv.Client(), UserAgent: "warden/test"}
	ctx := context.Background()

	hits, err := c.Search(ctx, "chunky", "fabric", "26.3", "mod", 10)
	if err != nil || len(hits) != 1 || hits[0].Slug != "chunky" || hits[0].ProjectID != "fALzjamp" {
		t.Fatalf("search = %+v, %v", hits, err)
	}
	if packs, err := c.SearchPacks(ctx, "chunky", 10); err != nil || len(packs) != 0 {
		t.Fatalf("pack search = %+v, %v", packs, err)
	}

	vs, err := c.Versions(ctx, "chunky", "fabric", "26.3")
	if err != nil || len(vs) != 2 || vs[0].Number != "1.4.20" || vs[1].Number != "1.4.10" {
		t.Fatalf("versions for 26.3 = %+v, %v", vs, err)
	}
	if len(vs[0].RequiredDeps) != 1 || vs[0].RequiredDeps[0].ProjectID != "P7dR8mSH" {
		t.Fatalf("Chunky's dependency = %+v", vs[0].RequiredDeps)
	}
	if none, err := c.Versions(ctx, "lithium", "fabric", "26.4"); err != nil || len(none) != 0 {
		t.Fatalf("Lithium for 26.4 = %+v, %v", none, err)
	}
	// Warden shows the version number: Lithium's carries its Minecraft version, as on Modrinth.
	if l, err := c.Versions(ctx, "lithium", "fabric", "26.3"); err != nil || len(l) != 1 || !strings.Contains(l[0].Number, "26.3") {
		t.Fatalf("Lithium for 26.3 = %+v, %v", l, err)
	}
	if hits, err := c.Search(ctx, "lithium", "fabric", "26.4", "mod", 10); err != nil || len(hits) != 0 {
		t.Fatalf("search for 26.4 = %+v, %v", hits, err)
	}

	// The download is a jar Warden can name, whose hash leads back to its version.
	old := vs[1]
	jar := get(t, srv, old.URL)
	if sum := sha1.Sum(jar); hex.EncodeToString(sum[:]) != old.SHA1 { //nolint:gosec // Modrinth's hash
		t.Fatalf("jar hash %x, version says %s", sum, old.SHA1)
	}
	meta, err := modmeta.Read(bytes.NewReader(jar), int64(len(jar)), modmeta.DefaultLimits)
	if err != nil || meta.Loader != "fabric" || meta.Name != "Chunky" || !slices.Contains(meta.Depends, "fabric-api") {
		t.Fatalf("jar meta = %+v, %v", meta, err)
	}
	byHash, err := c.ByHashes(ctx, []string{old.SHA1, "0000"})
	if err != nil || len(byHash) != 1 || byHash[old.SHA1].ID != "Chk263aa" {
		t.Fatalf("by hash = %+v, %v", byHash, err)
	}

	if v, err := c.Version(ctx, "Fap263aa"); err != nil || v.ProjectID != "P7dR8mSH" {
		t.Fatalf("version = %+v, %v", v, err)
	}
	ps, err := c.Projects(ctx, []string{"fALzjamp", "P7dR8mSH", "nope"})
	if err != nil || len(ps) != 2 || ps[1].Title != "Fabric API" {
		t.Fatalf("projects = %+v, %v", ps, err)
	}
}

// A malformed list parameter is refused, as on Modrinth.
func TestMalformedParameter(t *testing.T) {
	srv := httptest.NewServer(fakemodrinth.Default().Handler())
	t.Cleanup(srv.Close)
	res, err := srv.Client().Get(srv.URL + "/v2/project/chunky/version?loaders=fabric")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %s", res.Status)
	}
}

func get(t *testing.T, srv *httptest.Server, url string) []byte {
	t.Helper()
	res, err := srv.Client().Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s", url, res.Status)
	}
	b, _ := io.ReadAll(res.Body)
	return b
}
