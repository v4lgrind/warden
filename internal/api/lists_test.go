package api_test

import "testing"

func TestListsEndpoints(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) { return "Added Notch to the whitelist\n", nil }

	if code, _, arr := e.do(t, "GET", "/api/servers/survie/lists/whitelist", ""); code != 200 || len(arr) != 0 {
		t.Fatalf("GET %d %v", code, arr)
	}
	if code, obj, _ := e.do(t, "POST", "/api/servers/survie/lists/whitelist", `{"name":"Notch"}`); code != 204 {
		t.Fatalf("POST %d %v", code, obj)
	}
	if code, _, _ := e.do(t, "DELETE", "/api/servers/survie/lists/whitelist/Notch", ""); code != 204 {
		t.Fatalf("DELETE %d", code)
	}
	if code, _, _ := e.do(t, "GET", "/api/servers/survie/lists/friends", ""); code != 404 {
		t.Fatalf("unknown list %d", code)
	}
	rec := send(t, e.h, req{method: "POST", path: "/api/servers/survie/lists/whitelist", cookie: e.cookie, body: `{"name":"bad name"}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"name_invalid","field":"name"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestListEditWhileStarting409(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait() // running, health still "starting"
	rec := send(t, e.h, req{method: "POST", path: "/api/servers/survie/lists/whitelist", cookie: e.cookie, body: `{"name":"Notch"}`})
	if rec.Code != 409 || body(rec) != `{"error":{"code":"server_busy"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}
