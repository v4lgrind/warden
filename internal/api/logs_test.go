package api_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLogsEndpoints(t *testing.T) {
	e := onlineServer(t)
	dir := filepath.Join(e.svc.DataDir, "servers", "survie", "data", "logs")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "latest.log"), []byte("[14:00:01] [Server thread/INFO]: Done\n[14:02:01] [Server thread/ERROR]: Boom\n"), 0o644)
	_ = os.Symlink("/etc/passwd", filepath.Join(dir, "2026-12-01-1.log.gz"))

	code, _, arr := e.do(t, "GET", "/api/servers/survie/logs", "")
	if code != 200 || len(arr) != 1 {
		t.Fatalf("%d %v", code, arr)
	}
	f, _ := arr[0].(map[string]any)
	if f["name"] != "latest.log" || f["size"] == nil || f["modified"] == nil {
		t.Fatalf("%v", f)
	}
	code, obj, _ := e.do(t, "GET", "/api/servers/survie/logs/latest.log?level=error", "")
	entries, _ := obj["entries"].([]any)
	if code != 200 || len(entries) != 1 || obj["hasMore"] != false {
		t.Fatalf("%d %v", code, obj)
	}
	first, _ := entries[0].(map[string]any)
	if first["n"] != 2.0 || first["level"] != "ERROR" || first["text"] != "Boom" || first["time"] != "14:02:01" || first["thread"] != "Server thread" {
		t.Fatalf("%v", first)
	}
	errs, _ := obj["errorLines"].([]any)
	if len(errs) != 1 {
		t.Fatalf("errorLines = %v", obj["errorLines"])
	}
	if code, obj, _ = e.do(t, "GET", "/api/servers/survie/logs/latest.log?q=done&before=2&limit=10", ""); code != 200 {
		t.Fatalf("%d %v", code, obj)
	}
	if code, obj, _ = e.do(t, "GET", "/api/servers/survie/logs/debug.log", ""); code != 404 || errCode(obj) != "log_not_found" {
		t.Fatalf("%d %v", code, obj)
	}
	if code, obj, _ = e.do(t, "GET", "/api/servers/survie/logs/2026-12-01-1.log.gz", ""); code != 409 || errCode(obj) != "file_not_regular" {
		t.Fatalf("%d %v", code, obj)
	}
	if code, obj, _ = e.do(t, "GET", "/api/servers/survie/logs/latest.log?limit=abc", ""); code != 400 {
		t.Fatalf("bad limit: %d %v", code, obj)
	}
}

func errCode(obj map[string]any) string {
	e, _ := obj["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestLogsSeenEndpoint(t *testing.T) {
	e := onlineServer(t)
	_, _ = e.svc.DB.Exec(`UPDATE servers SET logs_alert_at = '2026-12-03T14:00:00Z' WHERE id = 'survie'`)
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie", ""); obj["logAlert"] != true {
		t.Fatalf("logAlert = %v", obj["logAlert"])
	}
	if code, _, _ := e.do(t, "POST", "/api/servers/survie/logs/seen", ""); code != 204 {
		t.Fatalf("code = %d", code)
	}
	if _, obj, _ := e.do(t, "GET", "/api/servers/survie", ""); obj["logAlert"] != false {
		t.Fatalf("logAlert = %v", obj["logAlert"])
	}
}
