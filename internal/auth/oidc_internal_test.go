package auth

import (
	"bytes"
	"testing"
	"time"
)

func TestSealFlowRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	f := flowState{State: "s", Nonce: "n", Verifier: "v", Mode: "link", UserID: 1, Exp: time.Now().Add(10 * time.Minute).Unix()}
	v, err := sealFlow(key, f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := openFlow(key, v)
	if err != nil || got != f {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestOpenFlowRejectsTamperedOrExpired(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	v, _ := sealFlow(key, flowState{State: "s", Mode: "login", Exp: time.Now().Add(time.Minute).Unix()})
	tampered := []byte(v)
	tampered[len(tampered)/2] ^= 1
	if tampered[len(tampered)/2] == '=' || string(tampered) == v {
		t.Fatal("bad tamper")
	}
	if _, err := openFlow(key, string(tampered)); err == nil {
		t.Fatal("tampered flow accepted")
	}
	if _, err := openFlow(bytes.Repeat([]byte{8}, 32), v); err == nil {
		t.Fatal("flow from another key accepted")
	}
	old, _ := sealFlow(key, flowState{State: "s", Mode: "login", Exp: time.Now().Add(-time.Second).Unix()})
	if _, err := openFlow(key, old); err == nil {
		t.Fatal("expired flow accepted")
	}
	if _, err := openFlow(key, "garbage"); err == nil {
		t.Fatal("garbage accepted")
	}
}
