package auth_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"warden/internal/auth"
	"warden/internal/store"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                   { return &clock{time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)} }
func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func newStore(t *testing.T) (*auth.Store, *clock, *sql.DB) {
	c := newClock()
	db := openDB(t)
	return &auth.Store{DB: db, Now: c.now}, c, db
}

func TestHashVerifyRoundTrip(t *testing.T) {
	h, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := auth.VerifyPassword(h, "correct horse battery")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestVerifyRejectsWrongPassword(t *testing.T) {
	h, _ := auth.HashPassword("correct horse battery")
	if ok, _ := auth.VerifyPassword(h, "wrong horse battery"); ok {
		t.Fatal("wrong password accepted")
	}
}

func TestHashIsSaltedAndPHC(t *testing.T) {
	a, _ := auth.HashPassword("same password!")
	b, _ := auth.HashPassword("same password!")
	if a == b {
		t.Fatal("hashes are not salted")
	}
	if !strings.HasPrefix(a, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("hash = %s", a)
	}
}

func TestSetupOnlyOnce(t *testing.T) {
	s, _, _ := newStore(t)
	ctx := context.Background()
	if need, _ := s.NeedsSetup(ctx); !need {
		t.Fatal("NeedsSetup should be true on an empty database")
	}
	if err := s.CreateAdmin(ctx, "salim", "long enough pw"); err != nil {
		t.Fatal(err)
	}
	if need, _ := s.NeedsSetup(ctx); need {
		t.Fatal("NeedsSetup should be false after setup")
	}
	if err := s.CreateAdmin(ctx, "other", "long enough pw"); !errors.Is(err, auth.ErrAlreadySetUp) {
		t.Fatalf("err = %v", err)
	}
}

func TestSetupRejectsShortPassword(t *testing.T) {
	s, _, _ := newStore(t)
	if err := s.CreateAdmin(context.Background(), "salim", "123456789"); !errors.Is(err, auth.ErrWeakPassword) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoginIssuesSessionStoredHashed(t *testing.T) {
	s, c, db := newStore(t)
	ctx := context.Background()
	_ = s.CreateAdmin(ctx, "salim", "long enough pw")
	token, exp, err := s.Login(ctx, "salim", "long enough pw")
	if err != nil {
		t.Fatal(err)
	}
	if !exp.Equal(c.now().Add(30 * 24 * time.Hour)) {
		t.Fatalf("expires = %v", exp)
	}
	var n int
	_ = db.QueryRow(`SELECT count(*) FROM sessions WHERE token_hash = ?`, token).Scan(&n)
	if n != 0 {
		t.Fatal("token stored in clear")
	}
	if _, _, err := s.Login(ctx, "salim", "nope nope nope"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
	if _, _, err := s.Login(ctx, "nobody", "long enough pw"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}
}

func TestAuthenticateRenewsAfter24h(t *testing.T) {
	s, c, _ := newStore(t)
	ctx := context.Background()
	_ = s.CreateAdmin(ctx, "salim", "long enough pw")
	token, _, _ := s.Login(ctx, "salim", "long enough pw")

	c.advance(time.Hour)
	u, renewed, err := s.Authenticate(ctx, token)
	if err != nil || u.Username != "salim" || renewed != nil {
		t.Fatalf("u=%v renewed=%v err=%v", u, renewed, err)
	}
	c.advance(25 * time.Hour)
	_, renewed, err = s.Authenticate(ctx, token)
	if err != nil || renewed == nil || !renewed.Equal(c.now().Add(30*24*time.Hour)) {
		t.Fatalf("renewed=%v err=%v", renewed, err)
	}
}

func TestSessionExpiresAfter30DaysIdle(t *testing.T) {
	s, c, _ := newStore(t)
	ctx := context.Background()
	_ = s.CreateAdmin(ctx, "salim", "long enough pw")
	token, _, _ := s.Login(ctx, "salim", "long enough pw")
	c.advance(31 * 24 * time.Hour)
	if _, _, err := s.Authenticate(ctx, token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("err = %v", err)
	}
}

func TestLogoutInvalidatesToken(t *testing.T) {
	s, _, _ := newStore(t)
	ctx := context.Background()
	_ = s.CreateAdmin(ctx, "salim", "long enough pw")
	token, _, _ := s.Login(ctx, "salim", "long enough pw")
	if err := s.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Authenticate(ctx, token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("err = %v", err)
	}
}

func TestLimiter(t *testing.T) {
	c := newClock()
	l := auth.NewLimiter(5, time.Minute)
	l.Now = c.now
	for i := range 5 {
		if !l.Allow("1.2.3.4") {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if l.Allow("1.2.3.4") {
		t.Fatal("6th attempt allowed")
	}
	if !l.Allow("5.6.7.8") {
		t.Fatal("other key refused")
	}
	c.advance(61 * time.Second)
	if !l.Allow("1.2.3.4") {
		t.Fatal("refused after the window")
	}
}

func TestLimiterUndo(t *testing.T) {
	l := auth.NewLimiter(1, time.Minute)
	if !l.Allow("a") {
		t.Fatal("first refused")
	}
	l.Undo("a")
	if !l.Allow("a") {
		t.Fatal("refused after Undo")
	}
	if l.Allow("a") {
		t.Fatal("limit lost after Undo")
	}
	l.Undo("never seen") // must not panic
}

// However often it is used, a session ends 90 days after signing in.
func TestSessionHasAnAbsoluteEnd(t *testing.T) {
	s, c, _ := newStore(t)
	ctx := context.Background()
	_ = s.CreateAdmin(ctx, "salim", "long enough pw")
	token, _, _ := s.Login(ctx, "salim", "long enough pw")
	start := c.now()
	for range 4 { // days 20, 40, 60, 80: used, so renewed
		c.advance(20 * 24 * time.Hour)
		_, renewed, err := s.Authenticate(ctx, token)
		if err != nil || renewed == nil {
			t.Fatalf("at %s: renewed=%v err=%v", c.now().Sub(start), renewed, err)
		}
		if end := start.Add(auth.SessionMaxAge); renewed.After(end) {
			t.Fatalf("renewed until %s, past the end %s", renewed, end)
		}
	}
	c.advance(11 * 24 * time.Hour)
	if _, _, err := s.Authenticate(ctx, token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("day 91: err = %v", err)
	}
}

func TestChangePassword(t *testing.T) {
	s, _, _ := newStore(t)
	ctx := context.Background()
	_ = s.CreateAdmin(ctx, "salim", "long enough pw")
	mine, _, _ := s.Login(ctx, "salim", "long enough pw")
	other, _, _ := s.Login(ctx, "salim", "long enough pw")
	u, _, _ := s.Authenticate(ctx, mine)

	if err := s.ChangePassword(ctx, u.ID, "wrong wrong wrong", "another long pw", mine); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong current: %v", err)
	}
	if err := s.ChangePassword(ctx, u.ID, "long enough pw", "short", mine); !errors.Is(err, auth.ErrWeakPassword) {
		t.Fatalf("weak: %v", err)
	}
	if err := s.Check(ctx, other); err != nil {
		t.Fatalf("a refused change signed the other session out: %v", err)
	}
	if err := s.ChangePassword(ctx, u.ID, "long enough pw", "another long pw", mine); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(ctx, mine); err != nil {
		t.Fatalf("own session: %v", err)
	}
	if err := s.Check(ctx, other); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("other session survived: %v", err)
	}
	if _, _, err := s.Login(ctx, "salim", "long enough pw"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("old password: %v", err)
	}
	if _, _, err := s.Login(ctx, "salim", "another long pw"); err != nil {
		t.Fatalf("new password: %v", err)
	}
}

// Check looks at a session without extending it: an open console would
// otherwise renew it forever.
func TestCheckDoesNotRenew(t *testing.T) {
	s, c, _ := newStore(t)
	ctx := context.Background()
	_ = s.CreateAdmin(ctx, "salim", "long enough pw")
	token, _, _ := s.Login(ctx, "salim", "long enough pw")
	c.advance(29 * 24 * time.Hour)
	if err := s.Check(ctx, token); err != nil {
		t.Fatal(err)
	}
	c.advance(2 * 24 * time.Hour)
	if err := s.Check(ctx, token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("err = %v", err)
	}
}
