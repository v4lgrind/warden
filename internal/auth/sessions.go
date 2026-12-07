package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// SessionTTL is how long a session lives without use.
	SessionTTL = 30 * 24 * time.Hour
	// renewAfter limits session renewals (and cookie rewrites) to once a day.
	renewAfter = 24 * time.Hour
	// MinPasswordLen is the minimum admin password length, in characters.
	MinPasswordLen = 10
	maxUsernameLen = 32
)

var (
	ErrAlreadySetUp       = errors.New("auth: admin already exists")
	ErrWeakPassword       = errors.New("auth: password too short")
	ErrUsernameRequired   = errors.New("auth: username required")
	ErrInvalidCredentials = errors.New("auth: invalid credentials")
	ErrInvalidSession     = errors.New("auth: invalid or expired session")
)

// hashPassword is swapped in tests to count hashes.
var hashPassword = HashPassword

// User is the authenticated admin.
type User struct {
	ID       int64
	Username string
}

// Store keeps the admin account and sessions in SQLite.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// NeedsSetup reports whether no admin account exists yet.
func (s *Store) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n == 0, err
}

// CreateAdmin creates the single admin account. It fails once one exists.
func (s *Store) CreateAdmin(ctx context.Context, username, pw string) error {
	username = strings.TrimSpace(username)
	if username == "" || utf8.RuneCountInString(username) > maxUsernameLen {
		return ErrUsernameRequired
	}
	if utf8.RuneCountInString(pw) < MinPasswordLen {
		return ErrWeakPassword
	}
	// Cheap check first: hashing costs 64 MiB, so never hash once setup is done.
	if need, err := s.NeedsSetup(ctx); err != nil {
		return err
	} else if !need {
		return ErrAlreadySetUp
	}
	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	// The NOT EXISTS guard makes concurrent setups race-safe: only one row lands.
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO users(username, password_hash, created_at)
		 SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)`,
		username, hash, ts(s.now()))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAlreadySetUp
	}
	return nil
}

// Login checks the credentials and opens a session. It returns the session
// token (to put in the cookie) and its expiry.
func (s *Store) Login(ctx context.Context, username, pw string) (string, time.Time, error) {
	var id int64
	var hash string
	err := s.DB.QueryRowContext(ctx, `SELECT id, password_hash FROM users WHERE username = ?`,
		strings.TrimSpace(username)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		// Spend the same time as a real check so usernames can't be probed by timing.
		_, _ = VerifyPassword(dummyHash, pw)
		return "", time.Time{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", time.Time{}, err
	}
	ok, err := VerifyPassword(hash, pw)
	if err != nil {
		return "", time.Time{}, err
	}
	if !ok {
		return "", time.Time{}, ErrInvalidCredentials
	}
	return s.newSession(ctx, id)
}

// newSession opens a session for a user.
func (s *Store) newSession(ctx context.Context, id int64) (string, time.Time, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	exp := now.Add(SessionTTL)
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO sessions(token_hash, user_id, created_at, expires_at, renewed_at) VALUES (?, ?, ?, ?, ?)`,
		hashToken(token), id, ts(now), ts(exp), ts(now))
	if err != nil {
		return "", time.Time{}, err
	}
	return token, exp, nil
}

// Authenticate resolves a session token. When the session was last renewed
// more than a day ago, it is extended and the new expiry is returned so the
// caller can refresh the cookie.
func (s *Store) Authenticate(ctx context.Context, token string) (User, *time.Time, error) {
	var u User
	var expStr, renewedStr string
	err := s.DB.QueryRowContext(ctx,
		`SELECT u.id, u.username, s.expires_at, s.renewed_at
		 FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`,
		hashToken(token)).Scan(&u.ID, &u.Username, &expStr, &renewedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, nil, ErrInvalidSession
	}
	if err != nil {
		return User{}, nil, err
	}
	exp, err1 := time.Parse(time.RFC3339Nano, expStr)
	renewed, err2 := time.Parse(time.RFC3339Nano, renewedStr)
	if err := errors.Join(err1, err2); err != nil {
		return User{}, nil, err
	}
	now := s.now()
	if !now.Before(exp) {
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
		return User{}, nil, ErrInvalidSession
	}
	if now.Sub(renewed) < renewAfter {
		return u, nil, nil
	}
	newExp := now.Add(SessionTTL)
	if _, err := s.DB.ExecContext(ctx, `UPDATE sessions SET expires_at = ?, renewed_at = ? WHERE token_hash = ?`,
		ts(newExp), ts(now), hashToken(token)); err != nil {
		return User{}, nil, err
	}
	return u, &newExp, nil
}

// Logout deletes the session server-side, so a copied cookie stops working.
func (s *Store) Logout(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// dummyHash is verified when the username does not exist (timing equalisation).
var dummyHash = func() string {
	h, err := HashPassword("warden-dummy-password")
	if err != nil {
		panic(err)
	}
	return h
}()
