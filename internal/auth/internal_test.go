package auth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"warden/internal/store"
)

// Once the admin exists, setup must answer without paying for an argon2 hash
// (64 MiB each): otherwise anyone can exhaust memory with repeated requests.
func TestCreateAdminAfterSetupSkipsHashing(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "warden.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s := &Store{DB: db}
	if err := s.CreateAdmin(context.Background(), "salim", "long enough pw"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	orig := hashPassword
	hashPassword = func(pw string) (string, error) { calls++; return orig(pw) }
	defer func() { hashPassword = orig }()
	if err := s.CreateAdmin(context.Background(), "x", "long enough pw"); !errors.Is(err, ErrAlreadySetUp) {
		t.Fatalf("err = %v", err)
	}
	if calls != 0 {
		t.Fatalf("hashed %d time(s) after setup", calls)
	}
}
