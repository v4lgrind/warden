package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"warden/internal/auth"
)

const (
	flowCookieName = "warden_oidc"
	flowCookiePath = "/api/auth/oidc"
	callbackPath   = "/api/auth/oidc/callback"
)

// ssoConfig is the provider settings, or the reason SSO cannot be used.
func (d Deps) ssoConfig() (auth.OIDCConfig, string) {
	if d.OIDC == nil || d.Settings == nil {
		return auth.OIDCConfig{}, "sso_unavailable"
	}
	cfg := d.Settings.Get()
	o := cfg.OIDC
	if !o.Enabled || o.Issuer == "" || o.ClientID == "" {
		return auth.OIDCConfig{}, "sso_unavailable"
	}
	if cfg.Server.PublicURL == "" {
		return auth.OIDCConfig{}, "sso_needs_public_url"
	}
	return auth.OIDCConfig{Issuer: o.Issuer, ClientID: o.ClientID, ClientSecret: o.ClientSecret,
		RedirectURL: strings.TrimSuffix(cfg.Server.PublicURL, "/") + callbackPath}, ""
}

// ssoName is the provider name shown on the login page.
func (d Deps) ssoName() string {
	if d.Settings != nil {
		if n := strings.TrimSpace(d.Settings.Get().OIDC.DisplayName); n != "" {
			return n
		}
	}
	return "Pocket ID"
}

func (d Deps) allowedSubject() string {
	if d.Settings == nil {
		return ""
	}
	return d.Settings.Get().OIDC.AllowedSubject
}

// handleAuthMethods tells the login page whether to offer SSO: configured,
// reachable from outside, and with an account that may sign in.
func (d Deps) handleAuthMethods(w http.ResponseWriter, r *http.Request) {
	_, problem := d.ssoConfig()
	enabled := problem == ""
	if enabled && d.allowedSubject() == "" {
		_, linked, err := d.Auth.OIDCLink(r.Context())
		enabled = err == nil && linked
	}
	writeJSON(w, http.StatusOK, map[string]any{"sso": map[string]any{"enabled": enabled, "name": d.ssoName()}})
}

func setFlowCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: flowCookieName, Value: value, Path: flowCookiePath, MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r)})
}

// beginFlow seals a new flow in its cookie and returns the provider URL.
func (d Deps) beginFlow(w http.ResponseWriter, r *http.Request, c auth.OIDCConfig, mode string, userID int64) (string, error) {
	f := auth.NewFlow(mode, userID)
	to, err := d.OIDC.AuthURL(r.Context(), c, f.State, f.Nonce, f.Verifier)
	if err != nil {
		return "", err
	}
	sealed, err := auth.SealFlow(d.FlowKey, f)
	if err != nil {
		return "", err
	}
	setFlowCookie(w, r, sealed, int(auth.FlowTTL.Seconds()))
	return to, nil
}

func ssoRedirect(w http.ResponseWriter, r *http.Request, page, code string) {
	http.Redirect(w, r, page+"?sso_error="+url.QueryEscape(code), http.StatusFound)
}

// handleOIDCStart sends the browser to the provider to sign in.
func (d Deps) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	if d.LoginLimiter != nil && d.LoginLimiter.Blocked(d.clientIP(r)) {
		ssoRedirect(w, r, "/login", "rate_limited")
		return
	}
	c, problem := d.ssoConfig()
	if problem != "" {
		ssoRedirect(w, r, "/login", problem)
		return
	}
	to, err := d.beginFlow(w, r, c, "login", 0)
	if err != nil {
		ssoRedirect(w, r, "/login", "sso_unavailable")
		return
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// handleOIDCLink starts linking the signed-in admin to an SSO account. It is a
// POST answering {url} so the X-Warden check protects it.
func (d Deps) handleOIDCLink(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	if d.allowedSubject() != "" {
		writeError(w, http.StatusConflict, "sso_subject_locked")
		return
	}
	c, problem := d.ssoConfig()
	if problem != "" {
		writeError(w, http.StatusConflict, problem)
		return
	}
	to, err := d.beginFlow(w, r, c, "link", u.ID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sso_unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": to})
}

func (d Deps) handleOIDCUnlink(w http.ResponseWriter, r *http.Request) {
	u, _ := UserFrom(r.Context())
	if err := d.Auth.UnlinkOIDC(r.Context(), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal")
		return
	}
	_ = d.Audit.Record(r.Context(), u.Username, "auth.oidc_unlink", "", nil)
	w.WriteHeader(http.StatusNoContent)
}

// handleOIDCCallback is where the provider sends the browser back.
func (d Deps) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	ip := d.clientIP(r)
	fail := func(page, code string) {
		if d.LoginLimiter != nil && code != "sso_expired" && code != "sso_unavailable" {
			d.LoginLimiter.Hit(ip)
		}
		ssoRedirect(w, r, page, code)
	}
	var f auth.Flow
	if c, err := r.Cookie(flowCookieName); err == nil {
		f, err = auth.OpenFlow(d.FlowKey, c.Value)
		if err != nil {
			f = auth.Flow{}
		}
	}
	setFlowCookie(w, r, "", -1) // spent, whatever happens
	page := "/login"
	if f.Mode == "link" {
		page = "/settings"
	}
	if f.State == "" {
		ssoRedirect(w, r, page, "sso_expired")
		return
	}
	if d.LoginLimiter != nil && d.LoginLimiter.Blocked(ip) {
		ssoRedirect(w, r, page, "rate_limited")
		return
	}
	q := r.URL.Query()
	if q.Get("error") != "" || q.Get("state") != f.State {
		fail(page, "sso_failed")
		return
	}
	c, problem := d.ssoConfig()
	if problem != "" {
		ssoRedirect(w, r, page, "sso_unavailable")
		return
	}
	id, err := d.OIDC.Exchange(r.Context(), c, q.Get("code"), f.Verifier, f.Nonce)
	if err != nil {
		fail(page, "sso_failed")
		return
	}
	details := map[string]any{"issuer": id.Issuer, "subject": id.Subject}

	if f.Mode == "link" {
		u, ok := UserFrom(r.Context())
		if !ok || u.ID != f.UserID {
			ssoRedirect(w, r, page, "sso_expired")
			return
		}
		if err := d.Auth.LinkOIDC(r.Context(), u.ID, id); err != nil {
			ssoRedirect(w, r, page, "sso_failed")
			return
		}
		_ = d.Audit.Record(r.Context(), u.Username, "auth.oidc_link", "", details)
		http.Redirect(w, r, "/settings?sso=linked", http.StatusFound)
		return
	}

	token, exp, err := d.Auth.LoginOIDC(r.Context(), id, d.allowedSubject())
	if errors.Is(err, auth.ErrNotLinked) {
		_ = d.Audit.Record(r.Context(), "", "auth.oidc_refused", "", details)
		fail(page, "sso_refused")
		return
	}
	if err != nil {
		ssoRedirect(w, r, page, "sso_failed")
		return
	}
	who := ""
	if u, _, err := d.Auth.Authenticate(r.Context(), token); err == nil {
		who = u.Username
	}
	_ = d.Audit.Record(r.Context(), who, "auth.oidc_login", "", details)
	setSessionCookie(w, r, token, exp)
	http.Redirect(w, r, "/", http.StatusFound)
}
