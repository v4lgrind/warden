package api_test

import (
	"fmt"
	"testing"
)

func TestLogPatternRoutes(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	code, obj, _ := e.do(t, "POST", "/api/servers/survie/log-patterns", `{"name":"Grief","pattern":"(?i)grief"}`)
	if code != 201 || obj["pattern"] != "(?i)grief" {
		t.Fatalf("POST %d %v", code, obj)
	}
	id := int(obj["id"].(float64))
	if code, obj, _ := e.do(t, "POST", "/api/servers/survie/log-patterns", `{"pattern":"a(b"}`); code != 422 || obj["error"].(map[string]any)["code"] != "pattern_invalid" {
		t.Fatalf("invalid %d %v", code, obj)
	}
	if code, _, _ := e.do(t, "PUT", fmt.Sprintf("/api/servers/survie/log-patterns/%d", id), `{"name":"G","pattern":"grief"}`); code != 204 {
		t.Fatalf("PUT %d", code)
	}
	if code, _, arr := e.do(t, "GET", "/api/servers/survie/log-patterns", ""); code != 200 || len(arr) != 1 || arr[0].(map[string]any)["name"] != "G" {
		t.Fatalf("GET %d %v", code, arr)
	}
	if code, _, _ := e.do(t, "DELETE", fmt.Sprintf("/api/servers/survie/log-patterns/%d", id), ""); code != 204 {
		t.Fatalf("DELETE %d", code)
	}
	if code, _, _ := e.do(t, "DELETE", "/api/servers/survie/log-patterns/999", ""); code != 404 {
		t.Fatalf("DELETE missing %d", code)
	}
	if code, _, _ := e.do(t, "PUT", "/api/servers/survie/log-patterns/abc", `{"pattern":"x"}`); code != 404 {
		t.Fatalf("bad id %d", code)
	}
}
