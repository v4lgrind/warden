package api_test

import (
	"fmt"
	"testing"
)

func TestTaskRoutes(t *testing.T) {
	e := newServersEnv(t, true)
	e.do(t, "POST", "/api/servers", createBody)
	e.svc.Wait()
	code, obj, _ := e.do(t, "POST", "/api/servers/survie/tasks",
		`{"action":"restart","schedule":"0 4 * * *","warnings":[60,300],"warningText":"Redémarrage dans {delay}","lang":"fr","enabled":true}`)
	if code != 201 || obj["next"] == nil || fmt.Sprint(obj["warnings"]) != "[300 60]" {
		t.Fatalf("POST %d %v", code, obj)
	}
	id := int(obj["id"].(float64))
	if code, obj, _ := e.do(t, "POST", "/api/servers/survie/tasks", `{"action":"restart","schedule":"nope"}`); code != 422 || obj["error"].(map[string]any)["code"] != "schedule_invalid" {
		t.Fatalf("invalid %d %v", code, obj)
	}
	if code, _, _ := e.do(t, "PUT", fmt.Sprintf("/api/servers/survie/tasks/%d", id), `{"action":"command","command":"save-all","schedule":"0 5 * * *","enabled":false}`); code != 200 {
		t.Fatalf("PUT %d", code)
	}
	code, _, arr := e.do(t, "GET", "/api/servers/survie/tasks", "")
	if code != 200 || len(arr) != 1 || arr[0].(map[string]any)["command"] != "save-all" || arr[0].(map[string]any)["next"] != nil {
		t.Fatalf("GET %d %v", code, arr)
	}
	if code, _, _ := e.do(t, "PUT", "/api/servers/survie/tasks/999", `{"action":"restart","schedule":"0 4 * * *"}`); code != 404 {
		t.Fatalf("PUT missing %d", code)
	}
	if code, _, _ := e.do(t, "DELETE", fmt.Sprintf("/api/servers/survie/tasks/%d", id), ""); code != 204 {
		t.Fatalf("DELETE %d", code)
	}
	if code, _, _ := e.do(t, "DELETE", fmt.Sprintf("/api/servers/survie/tasks/%d", id), ""); code != 404 {
		t.Fatalf("DELETE twice %d", code)
	}
}
