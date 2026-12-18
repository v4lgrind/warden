package remotezip

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// bigZip holds a small manifest and a large incompressible file, like a modpack with its overrides.
func bigZip(t *testing.T) []byte { return packZip(t, false) }

// packZip puts the manifest first (as CurseForge does: far from the central directory) or last.
func packZip(t *testing.T, manifestFirst bool) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	manifest := func() {
		m, _ := w.Create("manifest.json")
		_, _ = m.Write([]byte(`{"name":"pack"}`))
	}
	if manifestFirst {
		manifest()
	}
	f, _ := w.CreateHeader(&zip.FileHeader{Name: "overrides/big.bin", Method: zip.Store})
	noise := make([]byte, 4<<20)
	rand.New(rand.NewSource(1)).Read(noise)
	_, _ = f.Write(noise)
	if !manifestFirst {
		manifest()
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// serve answers like the CurseForge CDN: /edge redirects to /final, which honours Range. sent counts body bytes.
func serve(t *testing.T, body []byte, ranges bool) (*httptest.Server, *atomic.Int64) {
	sent := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/edge":
			if r.Header.Get("Range") != "" {
				http.NotFound(w, r) // what edge.forgecdn.net does with a Range request
				return
			}
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/final":
			if !ranges {
				r.Header.Del("Range")
			}
			cw := &countWriter{ResponseWriter: w, n: sent}
			http.ServeContent(cw, r, "pack.zip", time.Time{}, bytes.NewReader(body))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, sent
}

type countWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return c.ResponseWriter.Write(p)
}

func TestReadFileFetchesOnlyWhatItNeeds(t *testing.T) {
	body := bigZip(t)
	srv, sent := serve(t, body, true)
	got, err := readFile(context.Background(), srv.Client(), srv.URL+"/edge", "manifest.json", 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"name":"pack"}` {
		t.Fatalf("got %q", got)
	}
	if n := sent.Load(); n > 1<<20 {
		t.Fatalf("downloaded %d bytes of a %d-byte zip", n, len(body))
	}
}

func TestReadFileManifestFirst(t *testing.T) {
	body := packZip(t, true)
	srv, sent := serve(t, body, true)
	got, err := readFile(context.Background(), srv.Client(), srv.URL+"/edge", "manifest.json", 1<<20)
	if err != nil || string(got) != `{"name":"pack"}` {
		t.Fatalf("got %q %v", got, err)
	}
	if n := sent.Load(); n > 1<<20 {
		t.Fatalf("downloaded %d bytes of a %d-byte zip", n, len(body))
	}
}

func TestReadFileMissingEntry(t *testing.T) {
	srv, _ := serve(t, bigZip(t), true)
	_, err := readFile(context.Background(), srv.Client(), srv.URL+"/edge", "modrinth.index.json", 1<<20)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestReadFileTooLarge(t *testing.T) {
	srv, _ := serve(t, bigZip(t), true)
	_, err := readFile(context.Background(), srv.Client(), srv.URL+"/edge", "overrides/big.bin", 1<<20)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("err = %v, want too large", err)
	}
}

func TestReadFileServerWithoutRange(t *testing.T) {
	srv, _ := serve(t, bigZip(t), false)
	_, err := readFile(context.Background(), srv.Client(), srv.URL+"/edge", "manifest.json", 1<<20)
	if !errors.Is(err, ErrNoRange) {
		t.Fatalf("err = %v, want ErrNoRange", err)
	}
}

// readFile opens the zip at url and reads one file of it.
func readFile(ctx context.Context, hc *http.Client, url, name string, limit int64) ([]byte, error) {
	zr, err := Open(ctx, hc, url)
	if err != nil {
		return nil, err
	}
	return Read(zr, name, limit)
}
