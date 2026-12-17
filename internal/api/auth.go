package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"warden/internal/audit"
	"warden/internal/auth"
	"warden/internal/config"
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
	// A chain of proxies sends a list: the first value is the browser's side.
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(proto), "https")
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

// peer is the address of the direct connection.
func peer(r *http.Request) netip.Addr {
	ap, _ := netip.ParseAddrPort(r.RemoteAddr)
	return ap.Addr().Unmap().WithZone("")
}

// trustedPeer reports whether the direct peer is a reverse proxy we trust:
// one of server.trusted_proxies, or when that is empty loopback or a private
// network (the bundled Caddy, a proxy on the same host, the compose network).
// Only then are X-Forwarded-* headers believed.
func (d Deps) trustedPeer(r *http.Request) bool {
	ip := peer(r)
	if d.Settings != nil {
		// Validated when warden.yaml was loaded.
		if proxies, _ := config.ParseProxies(d.Settings.Get().Server.TrustedProxies); len(proxies) > 0 {
			return slices.ContainsFunc(proxies, func(p netip.Prefix) bool { return p.Contains(ip) })
		}
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

// clientIP is the address used for rate limiting: the peer, or behind a
// trusted proxy the last address it appended to X-Forwarded-For. An IPv6
// client is its /64: it can pick any address inside.
func (d Deps) clientIP(r *http.Request) string {
	ip := peer(r)
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" && d.trustedPeer(r) {
		if a, err := netip.ParseAddr(strings.TrimSpace(xff[strings.LastIndex(xff, ",")+1:])); err == nil {
			ip = a.Unmap().WithZone("")
		}
	}
	if ip.Is6() {
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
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
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" && d.trustedPeer(r) {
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
	if d.LoginLimiter != nil && !d.LoginLimiter.Allow("setup|"+d.clientIP(r)) {
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var in struct {
		credentials
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	c := in.credentials
	if need, err := d.Auth.NeedsSetup(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	} else if need && !auth.SetupCodeMatches(d.SetupCode, in.Code) {
		writeFieldError(w, http.StatusUnprocessableEntity, "setup_code_invalid", "code")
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
	var c credentials
	if !decodeJSON(w, r, &c) {
		return
	}
	// Counted before the password is checked, so that parallel attempts cannot
	// all pass. Only failures stay counted: an admin signing in often is never
	// locked out.
	ip := d.clientIP(r)
	if d.LoginLimiter != nil && !d.LoginLimiter.Allow(ip) {
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	if d.startSession(w, r, c, http.StatusOK) && d.LoginLimiter != nil {
		d.LoginLimiter.Undo(ip)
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

// handleChangePassword replaces the admin's password and signs the other
// devices out.
func (d Deps) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	key := "password|" + d.clientIP(r)
	if d.LoginLimiter != nil && !d.LoginLimiter.Allow(key) {
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	u, _ := UserFrom(r.Context())
	err := d.Auth.ChangePassword(r.Context(), u.ID, in.Current, in.Password, sessionToken(r))
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeFieldError(w, http.StatusUnprocessableEntity, "current_password_wrong", "current")
		return
	}
	if d.LoginLimiter != nil {
		d.LoginLimiter.Undo(key)
	}
	if errors.Is(err, auth.ErrWeakPassword) {
		writeFieldError(w, http.StatusUnprocessableEntity, "password_too_short", "password")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	_ = d.Audit.Record(r.Context(), u.Username, "auth.password_change", "", nil)
	w.WriteHeader(http.StatusNoContent)
}

// handleLogoutOthers closes every session but this one.
func (d Deps) handleLogoutOthers(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	if err := d.Auth.LogoutOthers(r.Context(), u.ID, sessionToken(r)); err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	_ = d.Audit.Record(r.Context(), u.Username, "auth.logout_others", "", nil)
	w.WriteHeader(http.StatusNoContent)
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// sessionEnded reports whether the session that opened r is over (signed out,
// expired). A database hiccup does not end it.
func (d Deps) sessionEnded(ctx context.Context, r *http.Request) bool {
	return d.Auth == nil || errors.Is(d.Auth.Check(ctx, sessionToken(r)), auth.ErrInvalidSession)
}

func (d Deps) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]string{"username": u.Username})
}
