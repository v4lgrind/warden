package api_test

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestConfigGetPatch(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	code, obj, _ := e.do(t, "GET", "/api/servers/survie/config", "")
	values, _ := obj["values"].(map[string]any)
	fields, _ := obj["fields"].([]any)
	if code != 200 || obj["missing"] != true || values["difficulty"] != "easy" || len(fields) != 69 {
		t.Fatalf("%d missing=%v difficulty=%v fields=%d", code, obj["missing"], values["difficulty"], len(fields))
	}
	code, obj, _ = e.do(t, "PATCH", "/api/servers/survie/config", `{"changes":{"difficulty":"hard","max-players":"7"}}`)
	values, _ = obj["values"].(map[string]any)
	if code != 200 || values["difficulty"] != "hard" || values["max-players"] != "7" || obj["missing"] != false {
		t.Fatalf("%d %v", code, obj)
	}
}

func TestConfigPatchValidation422(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	rec := send(t, e.h, req{method: "PATCH", path: "/api/servers/survie/config", cookie: e.cookie, body: `{"changes":{"max-players":"lots"}}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"config.not_a_number","field":"props.max-players"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestConfigRequiresAuthAndCSRF(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	if rec := send(t, e.h, req{method: "GET", path: "/api/servers/survie/config"}); rec.Code != 401 {
		t.Fatalf("no session: %d", rec.Code)
	}
	rec := send(t, e.h, req{method: "PATCH", path: "/api/servers/survie/config", cookie: e.cookie, body: `{"changes":{}}`,
		headers: map[string]string{"X-Warden": ""}})
	if rec.Code != 403 {
		t.Fatalf("no CSRF header: %d", rec.Code)
	}
	if rec := send(t, e.h, req{method: "GET", path: "/api/servers/nope/config", cookie: e.cookie}); rec.Code != 404 {
		t.Fatalf("unknown server: %d", rec.Code)
	}
}

func TestNeedsRestartInJSON(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	_, obj, _ := e.do(t, "GET", "/api/servers/survie", "")
	if obj["needsRestart"] != false {
		t.Fatalf("needsRestart = %v", obj["needsRestart"])
	}
	e.do(t, "PATCH", "/api/servers/survie/config", `{"changes":{"difficulty":"hard"}}`)
	_, obj, _ = e.do(t, "GET", "/api/servers/survie", "")
	if obj["needsRestart"] != true || fmt.Sprint(obj["pendingChanges"]) != "[props.difficulty]" {
		b, _ := json.Marshal(obj)
		t.Fatalf("needsRestart/pendingChanges missing: %s", b)
	}
}

func TestPaperSettingsNotPaper409(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	rec := send(t, e.h, req{method: "GET", path: "/api/servers/survie/paper", cookie: e.cookie})
	if rec.Code != 409 || body(rec) != `{"error":{"code":"not_paper"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	rec = send(t, e.h, req{method: "PATCH", path: "/api/servers/survie/paper", cookie: e.cookie, body: `{"changes":{}}`})
	if rec.Code != 409 {
		t.Fatalf("PATCH %d %s", rec.Code, body(rec))
	}
}

func TestPaperSettingsEndpoint(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	if _, err := e.svc.DB.Exec(`UPDATE servers SET type = 'paper' WHERE id = 'survie'`); err != nil {
		t.Fatal(err)
	}
	code, obj, _ := e.do(t, "GET", "/api/servers/survie/paper", "")
	if code != 200 || obj["fields"] == nil {
		t.Fatalf("%d %v", code, obj)
	}
}
