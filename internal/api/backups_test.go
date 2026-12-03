package api_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// backedUp returns an online server with one finished manual backup.
func backedUp(t *testing.T) (*serversEnv, int64) {
	t.Helper()
	e := onlineServer(t)
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) { return "", nil }
	world := filepath.Join(e.svc.DataDir, "servers", "survie", "data", "world")
	_ = os.MkdirAll(world, 0o755)
	_ = os.WriteFile(filepath.Join(world, "level.dat"), []byte("level"), 0o644)
	if code, obj, _ := e.do(t, "POST", "/api/servers/survie/backups", `{"note":"avant Create"}`); code != 202 {
		t.Fatalf("backup %d %v", code, obj)
	}
	e.svc.Wait()
	var id int64
	if err := e.svc.DB.QueryRow(`SELECT id FROM backups WHERE kind = 'manual'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return e, id
}

func TestBackupsEndpoints(t *testing.T) {
	e, bid := backedUp(t)
	code, obj, _ := e.do(t, "GET", "/api/servers/survie/backups", "")
	if code != 200 {
		t.Fatalf("GET %d", code)
	}
	items := obj["items"].([]any)
	first := items[0].(map[string]any)
	if len(items) != 1 || first["kind"] != "manual" || first["note"] != "avant Create" || first["sizeBytes"].(float64) == 0 || first["createdAt"] == "" {
		t.Fatalf("items = %v", items)
	}
	sched := obj["schedule"].(map[string]any)
	if sched["spec"] != "0 4 * * *" || sched["keep"].(float64) != 7 || len(sched["nextRuns"].([]any)) != 3 {
		t.Fatalf("schedule = %v", sched)
	}
	if disk := obj["disk"].(map[string]any); disk["totalBytes"].(float64) == 0 || obj["running"] != false {
		t.Fatalf("disk = %v running = %v", disk, obj["running"])
	}

	rec := send(t, e.h, req{method: "POST", path: "/api/servers/survie/backups", cookie: e.cookie, body: `{"note":"` + strings.Repeat("x", 201) + `"}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"note_too_long","field":"note"}}` {
		t.Fatalf("long note %d %s", rec.Code, body(rec))
	}
	if code, _, _ := e.do(t, "PUT", "/api/servers/survie/backups/schedule", `{"spec":"0 */6 * * *","keep":3}`); code != 204 {
		t.Fatalf("schedule %d", code)
	}
	rec = send(t, e.h, req{method: "PUT", path: "/api/servers/survie/backups/schedule", cookie: e.cookie, body: `{"spec":"nope","keep":3}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"schedule_invalid","field":"spec"}}` {
		t.Fatalf("bad schedule %d %s", rec.Code, body(rec))
	}

	if code, _, _ := e.do(t, "POST", fmt.Sprintf("/api/servers/survie/backups/%d/restore", bid), ""); code != 202 {
		t.Fatalf("restore %d", code)
	}
	e.svc.Wait()
	rec = send(t, e.h, req{method: "POST", path: "/api/servers/survie/backups/9999/restore", cookie: e.cookie})
	if rec.Code != 404 || body(rec) != `{"error":{"code":"backup_not_found"}}` {
		t.Fatalf("restore unknown %d %s", rec.Code, body(rec))
	}
	if code, _, _ := e.do(t, "DELETE", fmt.Sprintf("/api/servers/survie/backups/%d", bid), ""); code != 204 {
		t.Fatalf("delete %d", code)
	}
	if code, _, _ := e.do(t, "DELETE", fmt.Sprintf("/api/servers/survie/backups/%d", bid), ""); code != 404 {
		t.Fatalf("delete twice %d", code)
	}
	if code, _, _ := e.do(t, "GET", "/api/servers/survie/backups/abc/restore", ""); code != 405 && code != 404 {
		t.Fatalf("bad id %d", code)
	}
}

func TestBackupDiskFull409(t *testing.T) {
	e, _ := backedUp(t)
	e.svc.DiskUsage = func(string) (uint64, uint64, error) { return 1, 1 << 40, nil }
	rec := send(t, e.h, req{method: "POST", path: "/api/servers/survie/backups", cookie: e.cookie, body: `{}`})
	if rec.Code != 409 || body(rec) != `{"error":{"code":"disk_full"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestDownloadStreamsWithFilename(t *testing.T) {
	e, bid := backedUp(t)
	rec := send(t, e.h, req{method: "GET", path: fmt.Sprintf("/api/backups/%d/download", bid), cookie: e.cookie})
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, `attachment; filename="survie-manual-`) || !strings.HasSuffix(cd, `.tar.zst"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	var size int64
	_ = e.svc.DB.QueryRow(`SELECT size_bytes FROM backups WHERE id = ?`, bid).Scan(&size)
	if int64(rec.Body.Len()) != size {
		t.Fatalf("body %d bytes, want %d", rec.Body.Len(), size)
	}
}

func TestDownloadUnknown404(t *testing.T) {
	e := onlineServer(t)
	rec := send(t, e.h, req{method: "GET", path: "/api/backups/9999/download", cookie: e.cookie})
	if rec.Code != 404 || body(rec) != `{"error":{"code":"backup_not_found"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestBackupOverviewEndpoint(t *testing.T) {
	e, bid := backedUp(t)
	e.do(t, "POST", "/api/servers/survie/stop", "")
	e.svc.Wait()
	if code, _, _ := e.do(t, "DELETE", "/api/servers/survie", `{"confirm":"Survie"}`); code != 204 {
		t.Fatalf("delete server %d", code)
	}
	code, obj, _ := e.do(t, "GET", "/api/backups", "")
	if code != 200 || len(obj["servers"].([]any)) != 0 || obj["disk"] == nil {
		t.Fatalf("%d %v", code, obj)
	}
	deleted := obj["deleted"].([]any)
	if len(deleted) == 0 {
		t.Fatalf("deleted = %v", deleted)
	}
	d0 := deleted[0].(map[string]any)
	if d0["serverName"] != "Survie" || d0["sizeBytes"].(float64) == 0 {
		t.Fatalf("deleted[0] = %v", d0)
	}
	id := int64(d0["id"].(float64))
	if code, _, _ := e.do(t, "DELETE", fmt.Sprintf("/api/backups/%d", id), ""); code != 204 {
		t.Fatalf("delete archive %d", code)
	}
	_ = bid
}

func TestDeleteArchiveOfLiveServer409(t *testing.T) {
	e, bid := backedUp(t)
	rec := send(t, e.h, req{method: "DELETE", path: fmt.Sprintf("/api/backups/%d", bid), cookie: e.cookie})
	if rec.Code != 409 || body(rec) != `{"error":{"code":"backup_not_deleted_kind"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestBackupRoutesRequireAuthAndCSRF(t *testing.T) {
	e, bid := backedUp(t)
	for _, r := range []req{
		{method: "GET", path: "/api/servers/survie/backups"},
		{method: "GET", path: "/api/backups"},
		{method: "GET", path: fmt.Sprintf("/api/backups/%d/download", bid)},
	} {
		if rec := send(t, e.h, r); rec.Code != 401 {
			t.Fatalf("%s no session: %d", r.path, rec.Code)
		}
	}
	for _, r := range []req{
		{method: "POST", path: "/api/servers/survie/backups", body: `{}`},
		{method: "PUT", path: "/api/servers/survie/backups/schedule", body: `{"spec":"","keep":3}`},
		{method: "DELETE", path: fmt.Sprintf("/api/servers/survie/backups/%d", bid)},
		{method: "POST", path: fmt.Sprintf("/api/servers/survie/backups/%d/restore", bid)},
		{method: "DELETE", path: fmt.Sprintf("/api/backups/%d", bid)},
	} {
		r.cookie = e.cookie
		r.headers = map[string]string{"X-Warden": ""}
		if rec := send(t, e.h, r); rec.Code != 403 {
			t.Fatalf("%s %s no CSRF: %d", r.method, r.path, rec.Code)
		}
	}
}

func TestCreateWithBackupSchedule(t *testing.T) {
	e := newServersEnv(t, true)
	code, obj, _ := e.do(t, "POST", "/api/servers", `{"name":"Survie","version":"26.3","memoryMb":2048,"port":25565,"eula":true,"backupSchedule":"0 */6 * * *","backupKeep":3}`)
	if code != 202 {
		t.Fatalf("create %d %v", code, obj)
	}
	e.svc.Wait()
	_, obj, _ = e.do(t, "GET", "/api/servers/survie/backups", "")
	if s := obj["schedule"].(map[string]any); s["spec"] != "0 */6 * * *" || s["keep"].(float64) != 3 {
		t.Fatalf("schedule = %v", s)
	}
	code, _, _ = e.do(t, "POST", "/api/servers", `{"name":"Créatif","version":"26.3","memoryMb":2048,"port":25566,"eula":true,"backupSchedule":""}`)
	if code != 202 {
		t.Fatalf("disabled %d", code)
	}
	e.svc.Wait()
	if _, obj, _ = e.do(t, "GET", "/api/servers/creatif/backups", ""); obj["schedule"].(map[string]any)["spec"] != "" {
		t.Fatalf("disabled schedule = %v", obj["schedule"])
	}
	rec := send(t, e.h, req{method: "POST", path: "/api/servers", cookie: e.cookie, body: `{"name":"Autre","version":"26.3","memoryMb":2048,"port":25567,"eula":true,"backupSchedule":"nope"}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"schedule_invalid","field":"backupSchedule"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}

func TestCreateWithWorldOptions(t *testing.T) {
	e := newServersEnv(t, true)
	code, obj, _ := e.do(t, "POST", "/api/servers", `{"name":"Survie","version":"26.3","memoryMb":2048,"port":25565,"eula":true,"world":{"hardcore":"true","level-seed":"42"}}`)
	if code != 202 {
		t.Fatalf("create %d %v", code, obj)
	}
	e.svc.Wait()
	_, obj, _ = e.do(t, "GET", "/api/servers/survie/config", "")
	if v := obj["values"].(map[string]any); v["hardcore"] != "true" || v["level-seed"] != "42" || obj["worldExists"] != false {
		t.Fatalf("config = %v worldExists=%v", v, obj["worldExists"])
	}
	rec := send(t, e.h, req{method: "POST", path: "/api/servers", cookie: e.cookie, body: `{"name":"Autre","version":"26.3","memoryMb":2048,"port":25567,"eula":true,"world":{"level-type":"minecraft:moon"}}`})
	if rec.Code != 422 || body(rec) != `{"error":{"code":"config.not_allowed","field":"world.level-type"}}` {
		t.Fatalf("%d %s", rec.Code, body(rec))
	}
}
