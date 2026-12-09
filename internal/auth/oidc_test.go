package auth_test

import (
	"context"
	"errors"
	"testing"

	"warden/internal/auth"
)

func adminStore(t *testing.T) *auth.Store {
	t.Helper()
	s := &auth.Store{DB: openDB(t)}
	if err := s.CreateAdmin(context.Background(), "salim", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	return s
}

const issuer = "https://id.example.org"

func TestLoginOIDCAcceptsLinkedSubjectOnly(t *testing.T) {
	s := adminStore(t)
	ctx := context.Background()
	if _, _, err := s.LoginOIDC(ctx, auth.Identity{Issuer: issuer, Subject: "abc"}, ""); !errors.Is(err, auth.ErrNotLinked) {
		t.Fatalf("before linking: %v", err)
	}
	if err := s.LinkOIDC(ctx, 1, auth.Identity{Issuer: issuer, Subject: "abc"}); err != nil {
		t.Fatal(err)
	}
	link, ok, err := s.OIDCLink(ctx)
	if err != nil || !ok || link.Subject != "abc" || link.Issuer != issuer {
		t.Fatalf("link = %+v %v %v", link, ok, err)
	}
	token, _, err := s.LoginOIDC(ctx, auth.Identity{Issuer: issuer, Subject: "abc"}, "")
	if err != nil || token == "" {
		t.Fatalf("linked login: %v", err)
	}
	if u, _, err := s.Authenticate(ctx, token); err != nil || u.Username != "salim" {
		t.Fatalf("session user = %+v, %v", u, err)
	}
	for _, id := range []auth.Identity{{Issuer: issuer, Subject: "other"}, {Issuer: "https://evil.example", Subject: "abc"}} {
		if _, _, err := s.LoginOIDC(ctx, id, ""); !errors.Is(err, auth.ErrNotLinked) {
			t.Errorf("%+v: %v", id, err)
		}
	}
	if err := s.UnlinkOIDC(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.OIDCLink(ctx); ok {
		t.Fatal("still linked")
	}
	if _, _, err := s.LoginOIDC(ctx, auth.Identity{Issuer: issuer, Subject: "abc"}, ""); !errors.Is(err, auth.ErrNotLinked) {
		t.Fatalf("after unlinking: %v", err)
	}
}

func TestAllowedSubjectWins(t *testing.T) {
	s := adminStore(t)
	ctx := context.Background()
	if err := s.LinkOIDC(ctx, 1, auth.Identity{Issuer: issuer, Subject: "linked"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.LoginOIDC(ctx, auth.Identity{Issuer: issuer, Subject: "linked"}, "typed"); !errors.Is(err, auth.ErrNotLinked) {
		t.Fatalf("linked sub accepted although allowed_subject is set: %v", err)
	}
	if _, _, err := s.LoginOIDC(ctx, auth.Identity{Issuer: issuer, Subject: "typed"}, "typed"); err != nil {
		t.Fatalf("allowed_subject refused: %v", err)
	}
}

func TestLoginOIDCWithoutAdmin(t *testing.T) {
	s := &auth.Store{DB: openDB(t)}
	if _, _, err := s.LoginOIDC(context.Background(), auth.Identity{Issuer: issuer, Subject: "x"}, "x"); !errors.Is(err, auth.ErrNotLinked) {
		t.Fatalf("no admin: %v", err)
	}
}
