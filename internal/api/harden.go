package api

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// csp lets the app load nothing from elsewhere, except images: mod icons come
// from Modrinth's and CurseForge's CDNs. Inline styles are CodeMirror's and
// Vue's; inline scripts are refused.
const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; " +
	"font-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// withSecurityHeaders tells browsers to refuse foreign scripts and framing.
func (d Deps) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		// Only on the address the admin declared as HTTPS: on localhost or an IP,
		// browsers would then refuse every other plain HTTP service there.
		if u, err := url.Parse(d.publicURL()); err == nil && u.Scheme == "https" && strings.EqualFold(u.Host, r.Host) && isHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// bodyTimeout bounds the time a client takes to send a request's body.
var bodyTimeout = 30 * time.Second

const (
	// uploadTimeout replaces bodyTimeout for a modpack (up to 512 MiB).
	uploadTimeout = time.Hour
	// staticTimeout bounds the download of one file of the app.
	staticTimeout = 5 * time.Minute
)

// withDeadlines cuts clients that send or read too slowly on purpose. The
// server-wide ReadTimeout and WriteTimeout would also cut backup downloads
// and cancel long actions, so each request gets its own deadlines.
func withDeadlines(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Errors: the writer has no connection (tests).
		rc := http.NewResponseController(w)
		var write time.Time // none, and forget the previous request's
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			write = time.Now().Add(staticTimeout)
		}
		_ = rc.SetWriteDeadline(write)
		if r.Body != nil && r.Body != http.NoBody {
			_ = rc.SetReadDeadline(time.Now().Add(bodyTimeout))
			r.Body = &timedBody{r.Body, rc}
		}
		next.ServeHTTP(w, r)
	})
}

// timedBody lifts the read deadline once the body is fully read: left in
// place, it would cancel the request's context while the handler works.
type timedBody struct {
	io.ReadCloser
	rc *http.ResponseController
}

func (b *timedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		_ = b.rc.SetReadDeadline(time.Time{})
	}
	return n, err
}
