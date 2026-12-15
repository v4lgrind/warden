package api_test

import (
	"strings"
	"testing"
)

func TestVersionAPI(t *testing.T) {
	e := newServersEnv(t, true)
	if code, obj, _ := e.do(t, "POST", "/api/servers", `{"name":"Survie","version":"26.3","memoryMb":2048,"port":25565,"eula":true}`); code != 202 {
		t.Fatalf("create %d %v", code, obj)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")

	code, out := raw(t, e, "POST", "/api/servers/survie/version/preview", "application/json", `{"mcVersion":"26.4-pre-3"}`)
	if code != 200 || !strings.Contains(out, `"from":"26.3"`) || !strings.Contains(out, `"to":"26.4-pre-3"`) || !strings.Contains(out, `"downgrade":false`) {
		t.Fatalf("preview %d %s", code, out)
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/version/preview", "application/json", `{"mcVersion":"26.3"}`); code != 422 ||
		out != `{"error":{"code":"version_same","field":"mcVersion"}}` {
		t.Fatalf("same %d %s", code, out)
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/version/rollback", "application/json", `{}`); code != 409 || !strings.Contains(out, "no_version_change") {
		t.Fatalf("rollback before change %d %s", code, out)
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/version", "application/json", `{"mcVersion":"26.4-pre-3"}`); code != 202 {
		t.Fatalf("change %d %s", code, out)
	}
	e.svc.Wait()
	e.eng.SetHealth("warden-survie", "healthy")
	code, obj, _ := e.do(t, "GET", "/api/servers/survie", "")
	vc, _ := obj["versionChange"].(map[string]any)
	if code != 200 || obj["mcVersion"] != "26.4-pre-3" || vc == nil || vc["from"] != "26.3" || vc["to"] != "26.4-pre-3" || vc["at"] == "" || vc["kind"] != "version" {
		t.Fatalf("server %d %v", code, obj)
	}
	if code, out := raw(t, e, "POST", "/api/servers/survie/version/rollback", "application/json", `{}`); code != 202 {
		t.Fatalf("rollback %d %s", code, out)
	}
	e.svc.Wait()
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie", ""); obj["mcVersion"] != "26.3" || obj["versionChange"] != nil {
		t.Fatalf("after rollback %v", obj)
	}
}
