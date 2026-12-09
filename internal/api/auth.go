package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"warden/internal/audit"
	"warden/internal/auth"
)

const sessionCookieName = "warden_session"

type ctxKey int

const userKey ctxKey = 0

// UserFrom returns the authenticated admin, if any.
func UserFrom(ctx context.Context) (auth.User, bool) {
	u, ok := ctx.Value(userKey).(auth.User)
	return u, ok
}

func actor(r *http.Request) string {
	if u, ok := UserFrom(r.Context()); ok {
		return u.Username
	}
	return ""
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", Expires: exp,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

// withSession attaches the admin to the request context when the session
// cookie is valid, and refreshes the cookie when the session was renewed.
func (d Deps) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookieName)
		if d.Auth == nil || err != nil || c.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		u, renewed, err := d.Auth.Authenticate(r.Context(), c.Value)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		if renewed != nil {
			setSessionCookie(w, r, c.Value, *renewed)
		}
		ctx := audit.WithActor(context.WithValue(r.Context(), userKey, u), u.Username)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requireUser rejects requests without a valid session.
func requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := UserFrom(r.Context()); !ok {
			writeError(w, http.StatusUnauthorized, "unauthenticated")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// trustedPeer reports whether the direct peer is a reverse proxy we trust:
// loopback or a private network (the bundled Caddy, a proxy on the same host,
// the compose network). Only then are X-Forwarded-* headers believed.
func trustedPeer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// clientIP is the address used for rate limiting: the peer, or behind a
// trusted proxy the last address it appended to X-Forwarded-For.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" && trustedPeer(r) {
		parts := strings.Split(xff, ",")
		if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil {
			return ip.String()
		}
	}
	return host
}

// publicURL is warden.yaml's server.public_url ("" when unset).
func (d Deps) publicURL() string {
	if d.Settings == nil {
		return ""
	}
	return d.Settings.Get().Server.PublicURL
}

// allowedHosts are the hosts a browser Origin may name: the request Host, the
// public URL's host, and the X-Forwarded-Host set by a trusted proxy.
func (d Deps) allowedHosts(r *http.Request) []string {
	hosts := []string{r.Host}
	if u, err := url.Parse(d.publicURL()); err == nil && u.Host != "" {
		hosts = append(hosts, u.Host)
	}
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" && trustedPeer(r) {
		hosts = append(hosts, strings.TrimSpace(strings.Split(fh, ",")[0]))
	}
	return hosts
}

// sameOrigin reports whether the Origin header, when present, names Warden.
func (d Deps) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil {
		return false
	}
	for _, h := range d.allowedHosts(r) {
		if strings.EqualFold(u.Host, h) {
			return true
		}
	}
	return false
}

// withCSRF requires, on state-changing API requests, the X-Warden header
// (which a cross-site form cannot send) and a same-origin Origin header.
func (d Deps) withCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get("X-Warden") != "1" || !d.sameOrigin(r) {
				writeError(w, http.StatusForbidden, "csrf_failed")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

func (d Deps) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	need, err := d.Auth.NeedsSetup(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"needsSetup": need})
}

func (d Deps) handleSetup(w http.ResponseWriter, r *http.Request) {
	if d.LoginLimiter != nil && !d.LoginLimiter.Allow("setup|"+clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var c credentials
	if !decodeJSON(w, r, &c) {
		return
	}
	switch err := d.Auth.CreateAdmin(r.Context(), c.Username, c.Password); {
	case errors.Is(err, auth.ErrAlreadySetUp):
		writeError(w, http.StatusConflict, "already_set_up")
		return
	case errors.Is(err, auth.ErrUsernameRequired):
		writeFieldError(w, http.StatusUnprocessableEntity, "username_required", "username")
		return
	case errors.Is(err, auth.ErrWeakPassword):
		writeFieldError(w, http.StatusUnprocessableEntity, "password_too_short", "password")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	_ = d.Audit.Record(r.Context(), c.Username, "auth.setup", "", nil)
	_ = d.startSession(w, r, c, http.StatusCreated)
}

func (d Deps) handleLogin(w http.ResponseWriter, r *http.Request) {
	// Only failures count: an admin signing in often is never locked out.
	ip := clientIP(r)
	if d.LoginLimiter != nil && d.LoginLimiter.Blocked(ip) {
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var c credentials
	if !decodeJSON(w, r, &c) {
		return
	}
	if !d.startSession(w, r, c, http.StatusOK) && d.LoginLimiter != nil {
		d.LoginLimiter.Hit(ip)
	}
}

// startSession logs in and sets the cookie. It reports false on bad credentials.
func (d Deps) startSession(w http.ResponseWriter, r *http.Request, c credentials, status int) bool {
	token, exp, err := d.Auth.Login(r.Context(), c.Username, c.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		_ = d.Audit.Record(r.Context(), c.Username, "auth.login_failed", "", nil)
		writeError(w, http.StatusUnauthorized, "invalid_credentials")
		return false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return true
	}
	if status == http.StatusOK {
		_ = d.Audit.Record(r.Context(), c.Username, "auth.login", "", nil)
	}
	setSessionCookie(w, r, token, exp)
	writeJSON(w, status, map[string]string{"username": c.Username})
	return true
}

func (d Deps) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = d.Auth.Logout(r.Context(), c.Value)
		_ = d.Audit.Record(r.Context(), actor(r), "auth.logout", "", nil)
	}
	clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

func (d Deps) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"username": u.Username})
}
