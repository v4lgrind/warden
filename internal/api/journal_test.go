package api_test

import (
	"fmt"
	"testing"
)

func TestJournalActions(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	e.do(t, "POST", "/api/servers/survie/stop", "")
	e.svc.Wait()
	code, obj, _ := e.do(t, "GET", "/api/journal?source=actions", "")
	if code != 200 {
		t.Fatalf("code %d", code)
	}
	items := obj["items"].([]any)
	first := items[0].(map[string]any)
	if first["action"] != "server.stop" || first["target"] != "survie" || first["actor"] == nil || first["at"] == "" {
		t.Fatalf("first = %v", first)
	}
	last := items[len(items)-1].(map[string]any)
	if first["id"].(float64) <= last["id"].(float64) {
		t.Fatal("not newest first")
	}
	if obj["next"] != nil {
		t.Fatalf("next = %v", obj["next"])
	}
}

func TestJournalEventsByServer(t *testing.T) {
	e := newServersEnv(t, true)
	for _, ins := range []string{
		`INSERT INTO events(at, server_id, kind, details) VALUES ('2026-12-03T10:00:00Z', 'survie', 'crash', '{"exitCode":137}')`,
		`INSERT INTO events(at, server_id, kind, details) VALUES ('2026-12-03T11:00:00Z', 'creatif', 'lag', NULL)`,
		`INSERT INTO events(at, server_id, kind, details) VALUES ('2026-12-03T12:00:00Z', 'survie', 'backup_done', '{"kind":"auto"}')`,
	} {
		if _, err := e.svc.DB.Exec(ins); err != nil {
			t.Fatal(err)
		}
	}
	code, obj, _ := e.do(t, "GET", "/api/journal?source=events&server=survie", "")
	items := obj["items"].([]any)
	if code != 200 || len(items) != 2 {
		t.Fatalf("%d %v", code, items)
	}
	first := items[0].(map[string]any)
	if first["kind"] != "backup_done" || first["server"] != "survie" || first["details"].(map[string]any)["kind"] != "auto" {
		t.Fatalf("first = %v", first)
	}
	if items[1].(map[string]any)["details"].(map[string]any)["exitCode"].(float64) != 137 {
		t.Fatalf("second = %v", items[1])
	}
}

func TestJournalPagination(t *testing.T) {
	e := newServersEnv(t, true)
	for i := range 5 {
		_, _ = e.svc.DB.Exec(`INSERT INTO events(at, server_id, kind) VALUES (?, 'survie', 'lag')`, fmt.Sprintf("2026-12-03T1%d:00:00Z", i))
	}
	_, obj, _ := e.do(t, "GET", "/api/journal?source=events&limit=2", "")
	page1 := obj["items"].([]any)
	next := obj["next"]
	if len(page1) != 2 || next == nil {
		t.Fatalf("page1 %v next %v", page1, next)
	}
	_, obj, _ = e.do(t, "GET", fmt.Sprintf("/api/journal?source=events&limit=2&before=%d", int(next.(float64))), "")
	page2 := obj["items"].([]any)
	if len(page2) != 2 || page2[0].(map[string]any)["id"].(float64) >= page1[1].(map[string]any)["id"].(float64) {
		t.Fatalf("page2 %v", page2)
	}
	_, obj, _ = e.do(t, "GET", fmt.Sprintf("/api/journal?source=events&limit=2&before=%d", int(obj["next"].(float64))), "")
	if len(obj["items"].([]any)) != 1 || obj["next"] != nil {
		t.Fatalf("page3 %v", obj)
	}
	_, obj, _ = e.do(t, "GET", "/api/journal?source=events&limit=5000", "")
	if len(obj["items"].([]any)) != 5 {
		t.Fatalf("limit cap %v", obj)
	}
}

func TestJournalBadSource(t *testing.T) {
	e := newServersEnv(t, true)
	rec := send(t, e.h, req{method: "GET", path: "/api/journal?source=everything", cookie: e.cookie})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"source_invalid","field":"source"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	rec = send(t, e.h, req{method: "GET", path: "/api/journal?source=events&before=abc", cookie: e.cookie})
	if rec.Code != 400 || body(rec) != `{"error":{"code":"query_invalid","field":"before"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
	if rec := send(t, e.h, req{method: "GET", path: "/api/journal?source=events"}); rec.Code != 401 {
		t.Fatalf("no session %d", rec.Code)
	}
}
