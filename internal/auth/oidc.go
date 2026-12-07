package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// ErrNotLinked: the SSO account is not the admin's.
var ErrNotLinked = errors.New("auth: SSO account not linked to the admin")

// FlowTTL is how long a round trip to the provider may take.
const FlowTTL = 10 * time.Minute

// Identity is an account at an OIDC provider.
type Identity struct {
	Issuer, Subject, Email string
}

// OIDCConfig is what Warden needs to talk to a provider.
type OIDCConfig struct {
	Issuer, ClientID, ClientSecret, RedirectURL string
}

// OIDC signs in through an OpenID Connect provider (code flow with PKCE).
// Discovered providers are kept per issuer.
type OIDC struct {
	HTTP *http.Client // default: 10 s timeout

	mu        sync.Mutex
	providers map[string]*oidc.Provider
}

func (o *OIDC) client() *http.Client {
	if o.HTTP != nil {
		return o.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (o *OIDC) provider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	o.mu.Lock()
	p, ok := o.providers[issuer]
	o.mu.Unlock()
	if ok {
		return p, nil
	}
	p, err := oidc.NewProvider(oidc.ClientContext(ctx, o.client()), issuer)
	if err != nil {
		return nil, err // not kept: the provider may come back
	}
	o.mu.Lock()
	if o.providers == nil {
		o.providers = map[string]*oidc.Provider{}
	}
	o.providers[issuer] = p
	o.mu.Unlock()
	return p, nil
}

func oauthConfig(c OIDCConfig, p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: c.RedirectURL, Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}
}

// AuthURL is where the browser goes to sign in at the provider.
func (o *OIDC) AuthURL(ctx context.Context, c OIDCConfig, state, nonce, verifier string) (string, error) {
	p, err := o.provider(ctx, c.Issuer)
	if err != nil {
		return "", err
	}
	return oauthConfig(c, p).AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), nil
}

// Exchange turns the code the provider sent back into a verified identity.
func (o *OIDC) Exchange(ctx context.Context, c OIDCConfig, code, verifier, nonce string) (Identity, error) {
	p, err := o.provider(ctx, c.Issuer)
	if err != nil {
		return Identity{}, err
	}
	ctx = oidc.ClientContext(ctx, o.client())
	tok, err := oauthConfig(c, p).Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return Identity{}, err
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok || raw == "" {
		return Identity{}, errors.New("auth: no id_token")
	}
	idt, err := p.Verifier(&oidc.Config{ClientID: c.ClientID}).Verify(ctx, raw)
	if err != nil {
		return Identity{}, err
	}
	if idt.Nonce != nonce {
		return Identity{}, errors.New("auth: nonce mismatch")
	}
	var claims struct {
		Email string `json:"email"`
	}
	_ = idt.Claims(&claims)
	return Identity{Issuer: idt.Issuer, Subject: idt.Subject, Email: claims.Email}, nil
}

// RandomString is a URL-safe random value (state, nonce, PKCE verifier, keys).
func RandomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// NewKey draws a 32-byte key (the SSO flow cookie's, at each start).
func NewKey() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

// FlowState is kept in a short sealed cookie during a round trip to the provider.
type flowState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Mode     string `json:"m"` // login | link
	UserID   int64  `json:"u,omitempty"`
	Exp      int64  `json:"e"` // unix seconds
}

// Flow is the exported view of a flow, for the API.
type Flow = flowState

// NewFlow starts a round trip for mode ("login" or "link").
func NewFlow(mode string, userID int64) Flow {
	return flowState{State: RandomString(24), Nonce: RandomString(24), Verifier: oauth2.GenerateVerifier(),
		Mode: mode, UserID: userID, Exp: time.Now().Add(FlowTTL).Unix()}
}

// SealFlow and OpenFlow encrypt a flow for its cookie (AES-GCM, 32-byte key).
func SealFlow(key []byte, f Flow) (string, error) { return sealFlow(key, f) }
func OpenFlow(key []byte, v string) (Flow, error) { return openFlow(key, v) }

func sealFlow(key []byte, f flowState) (string, error) {
	aead, err := gcm(key)
	if err != nil {
		return "", err
	}
	plain, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, plain, nil)), nil
}

var errBadFlow = errors.New("auth: invalid or expired SSO flow")

func openFlow(key []byte, v string) (flowState, error) {
	aead, err := gcm(key)
	if err != nil {
		return flowState{}, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil || len(raw) < aead.NonceSize() {
		return flowState{}, errBadFlow
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return flowState{}, errBadFlow
	}
	var f flowState
	if json.Unmarshal(plain, &f) != nil || time.Now().Unix() >= f.Exp {
		return flowState{}, errBadFlow
	}
	return f, nil
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// LinkOIDC records the admin's SSO account (replacing a previous one).
func (s *Store) LinkOIDC(ctx context.Context, userID int64, id Identity) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO oidc_links(user_id, issuer, subject, linked_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET issuer = excluded.issuer, subject = excluded.subject, linked_at = excluded.linked_at`,
		userID, id.Issuer, id.Subject, ts(s.now()))
	return err
}

// UnlinkOIDC forgets the admin's SSO account.
func (s *Store) UnlinkOIDC(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM oidc_links WHERE user_id = ?`, userID)
	return err
}

// OIDCLink is the linked SSO account, if any.
func (s *Store) OIDCLink(ctx context.Context) (Identity, bool, error) {
	var id Identity
	err := s.DB.QueryRowContext(ctx, `SELECT issuer, subject FROM oidc_links ORDER BY user_id LIMIT 1`).Scan(&id.Issuer, &id.Subject)
	if errors.Is(err, sql.ErrNoRows) {
		return Identity{}, false, nil
	}
	return id, err == nil, err
}

// LoginOIDC opens a session for a verified SSO identity. With allowedSubject
// set (warden.yaml), only that sub is the admin (the caller checked the
// issuer); otherwise only the linked issuer and sub.
func (s *Store) LoginOIDC(ctx context.Context, id Identity, allowedSubject string) (string, time.Time, error) {
	var userID int64
	var err error
	if allowedSubject != "" {
		if id.Subject != allowedSubject {
			return "", time.Time{}, ErrNotLinked
		}
		err = s.DB.QueryRowContext(ctx, `SELECT id FROM users ORDER BY id LIMIT 1`).Scan(&userID)
	} else {
		err = s.DB.QueryRowContext(ctx, `SELECT user_id FROM oidc_links WHERE issuer = ? AND subject = ?`, id.Issuer, id.Subject).Scan(&userID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, ErrNotLinked
	}
	if err != nil {
		return "", time.Time{}, err
	}
	return s.newSession(ctx, userID)
}
