package mojang_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"warden/internal/mojang"
)

func TestOfflineUUID(t *testing.T) {
	// Java: UUID.nameUUIDFromBytes("OfflinePlayer:Notch".getBytes(UTF_8))
	if got := mojang.OfflineUUID("Notch"); got != "b50ad385-829d-3141-a216-7e7d7539ba7f" {
		t.Fatalf("got %s", got)
	}
}

func TestLookupCachesAndMapsErrors(t *testing.T) {
	var hits atomic.Int32
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch {
		case status != http.StatusOK:
			w.WriteHeader(status)
		case r.URL.Path == "/users/profiles/minecraft/notch":
			_, _ = w.Write([]byte(`{"id":"069a79f444e94726a5befca90e38aaf5","name":"Notch"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := &mojang.Client{BaseURL: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()

	uuid, name, err := c.Lookup(ctx, "notch")
	if err != nil || uuid != "069a79f4-44e9-4726-a5be-fca90e38aaf5" || name != "Notch" {
		t.Fatalf("%s %s %v", uuid, name, err)
	}
	if _, _, err := c.Lookup(ctx, "NOTCH"); err != nil || hits.Load() != 1 {
		t.Fatalf("not cached (case-insensitive): hits=%d err=%v", hits.Load(), err)
	}
	if _, _, err := c.Lookup(ctx, "nobody_here"); !errors.Is(err, mojang.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	status = http.StatusTooManyRequests
	if _, _, err := c.Lookup(ctx, "someone"); !errors.Is(err, mojang.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}
