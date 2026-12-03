package api_test

import (
	"context"
	"testing"
)

func TestSettingsEndpoint(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	code, obj, _ := e.do(t, "GET", "/api/servers/survie", "")
	if code != 200 || obj["autostart"] != true {
		t.Fatalf("%d autostart=%v", code, obj["autostart"])
	}
	code, obj, _ = e.do(t, "PATCH", "/api/servers/survie/settings", `{"name":"Survie des potes","memoryMb":3072,"autostart":false}`)
	if code != 200 || obj["name"] != "Survie des potes" || obj["memoryMb"] != float64(3072) || obj["autostart"] != false {
		t.Fatalf("%d %v", code, obj)
	}
	rec := send(t, e.h, req{method: "PATCH", path: "/api/servers/survie/settings", cookie: e.cookie, body: `{"memoryMb":1}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"memory_invalid","field":"memoryMb"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if rec := send(t, e.h, req{method: "PATCH", path: "/api/servers/survie/settings", body: `{}`}); rec.Code != 401 {
		t.Fatalf("no session: %d", rec.Code)
	}
	rec = send(t, e.h, req{method: "PATCH", path: "/api/servers/survie/settings", cookie: e.cookie, body: `{}`,
		headers: map[string]string{"X-Warden": ""}})
	if rec.Code != 403 {
		t.Fatalf("no CSRF header: %d", rec.Code)
	}
	if rec := send(t, e.h, req{method: "PATCH", path: "/api/servers/nope/settings", cookie: e.cookie, body: `{}`}); rec.Code != 404 {
		t.Fatalf("unknown: %d", rec.Code)
	}
}

func TestServerJSONLastCrash(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	_, obj, _ := e.do(t, "GET", "/api/servers/survie", "")
	if obj["lastCrash"] != nil {
		t.Fatalf("lastCrash = %v", obj["lastCrash"])
	}
	id := crashEvent(t, e)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET crash_unseen_event = ?, crash_attempts = 2, last_error = 'oom' WHERE id = 'survie'`, id)
	_ = e.eng.Stop(context.Background(), "warden-survie", 0)
	_, obj, _ = e.do(t, "GET", "/api/servers/survie", "")
	lc, _ := obj["lastCrash"].(map[string]any)
	crash, _ := obj["crash"].(map[string]any)
	if lc["cause"] != "oom" || lc["eventId"] != float64(id) || lc["at"] == "" {
		t.Fatalf("lastCrash = %v", obj["lastCrash"])
	}
	if crash["attempt"] != float64(2) || crash["maxAttempts"] != float64(3) {
		t.Fatalf("crash = %v", obj["crash"])
	}
}

func TestCrashSeenEndpoint(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	id := crashEvent(t, e)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET crash_unseen_event = ? WHERE id = 'survie'`, id)
	if code, _, _ := e.do(t, "POST", "/api/servers/survie/crash/seen", ""); code != 204 {
		t.Fatalf("code = %d", code)
	}
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie", ""); obj["lastCrash"] != nil {
		t.Fatalf("lastCrash = %v", obj["lastCrash"])
	}
	if code, _, _ := e.do(t, "POST", "/api/servers/nope/crash/seen", ""); code != 404 {
		t.Fatalf("unknown: %d", code)
	}
}

func crashEvent(t *testing.T, e *serversEnv) int64 {
	t.Helper()
	res, err := e.svc.DB.Exec(`INSERT INTO events(at, server_id, kind, details) VALUES ('2026-12-03T14:02:00Z', 'survie', 'crash', '{"cause":"oom"}')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}
