package api_test

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestComposeAPI(t *testing.T) {
	e := newServersEnv(t, true)
	if code, obj, _ := e.do(t, "POST", "/api/servers", `{"name":"Survie","version":"26.3","memoryMb":2048,"port":25565,"eula":true}`); code != 202 {
		t.Fatalf("create %d %v", code, obj)
	}
	e.svc.Wait()
	code, obj, _ := e.do(t, "GET", "/api/servers/survie/compose", "")
	content, _ := obj["content"].(string)
	if code != 200 || !strings.Contains(content, "services:") || !strings.Contains(content, `RCON_PASSWORD: "••••••••"`) {
		t.Fatalf("view %d %v", code, obj)
	}
	r := httptest.NewRequest("GET", "/api/servers/survie/compose?download=1", nil)
	r.AddCookie(e.cookie)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != 200 || rec.Header().Get("Content-Disposition") != `attachment; filename="survie-compose.yaml"` ||
		strings.Contains(rec.Body.String(), "••••••••") || !strings.Contains(rec.Body.String(), "RCON_PASSWORD: ") {
		t.Fatalf("download %d %v\n%s", rec.Code, rec.Header(), rec.Body.String())
	}
	if code, _, _ := e.do(t, "GET", "/api/servers/nope/compose", ""); code != 404 {
		t.Fatalf("unknown %d", code)
	}
}
