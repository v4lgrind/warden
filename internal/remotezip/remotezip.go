// Package remotezip reads one file of a zip served over HTTP without
// downloading the whole archive: a modpack zip can weigh hundreds of
// megabytes for a manifest of a few kilobytes.
package remotezip

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

var (
	// ErrNotFound: the zip has no such file.
	ErrNotFound = errors.New("remotezip: file not in the zip")
	// ErrNoRange: the server does not serve byte ranges.
	ErrNoRange = errors.New("remotezip: server does not serve byte ranges")
)

const (
	block    = 256 << 10 // bytes fetched per request at least
	maxFetch = 64 << 20  // bytes fetched in all: a central directory of 100,000 entries fits
)

// ReadFile returns the file name of the zip at url, refused past limit bytes.
func ReadFile(ctx context.Context, hc *http.Client, url, name string, limit int64) ([]byte, error) {
	zr, err := Open(ctx, hc, url)
	if err != nil {
		return nil, err
	}
	return Read(zr, name, limit)
}

// Open reads the central directory of the zip at url. The URL comes from the
// Modrinth or CurseForge API: only http(s) is followed, and the bytes fetched
// in all are capped. A HEAD request finds the final URL and the size (some
// CDNs refuse a ranged request on the address they redirect from), then
// ranged GETs read what the zip.Reader asks for.
func Open(ctx context.Context, hc *http.Client, url string) (*zip.Reader, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil, fmt.Errorf("remotezip: not an http(s) address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength <= 0 {
		return nil, fmt.Errorf("remotezip: HEAD %s: status %d", resp.Request.URL.Redacted(), resp.StatusCode)
	}
	r := &rangeReader{ctx: ctx, hc: hc, url: resp.Request.URL.String(), size: resp.ContentLength}
	return zip.NewReader(r, r.size)
}

// Read returns the file name of zr, refused past limit bytes.
func Read(zr *zip.Reader, name string, limit int64) ([]byte, error) {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		if f.UncompressedSize64 > uint64(limit) {
			return nil, fmt.Errorf("remotezip: %s too large", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = rc.Close() }()
		b, err := io.ReadAll(io.LimitReader(rc, limit+1))
		if err == nil && int64(len(b)) > limit {
			err = fmt.Errorf("remotezip: %s too large", name)
		}
		return b, err
	}
	return nil, ErrNotFound
}

// rangeReader is an io.ReaderAt over ranged GETs, keeping the last block.
type rangeReader struct {
	ctx  context.Context
	hc   *http.Client
	url  string
	size int64
	buf  []byte
	off  int64
	got  int64 // bytes fetched so far
}

func (r *rangeReader) ReadAt(p []byte, off int64) (int, error) {
	if off >= r.size {
		return 0, io.EOF
	}
	if off < r.off || off+int64(len(p)) > r.off+int64(len(r.buf)) {
		if err := r.fetch(off, max(int64(len(p)), block)); err != nil {
			return 0, err
		}
	}
	n := copy(p, r.buf[off-r.off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (r *rangeReader) fetch(off, n int64) error {
	end := min(off+n, r.size) - 1
	if r.got += end - off + 1; r.got > maxFetch {
		return fmt.Errorf("remotezip: more than %d bytes to read", maxFetch)
	}
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, end))
	resp, err := r.hc.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusPartialContent || !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", off)) {
		return ErrNoRange
	}
	b := make([]byte, end-off+1)
	if _, err := io.ReadFull(resp.Body, b); err != nil {
		return err
	}
	r.buf, r.off = b, off
	return nil
}
