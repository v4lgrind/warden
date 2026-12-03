package api_test

import "testing"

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
