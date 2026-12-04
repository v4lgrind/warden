package servers_test

import (
	"archive/tar"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"warden/internal/servers"
)

// world writes a small server folder: a world, a config, and things a backup skips.
func world(t *testing.T, e *env, id string) string {
	t.Helper()
	data := filepath.Join(e.dataDir, "servers", id, "data")
	files := map[string]string{
		"world/level.dat":               "level",
		"world/region/r.0.0.mca":        "region",
		"server.properties":             "motd=hi\n",
		"logs/latest.log":               "log",
		"libraries/x.jar":               "jar",
		"versions/26.3/server.jar":      "jar",
		"cache/mojang.json":             "{}",
		"config/x.json.tmp0123456789ab": "partial",
		"plugins/Essentials/config.yml": "a: 1",
	}
	for name, content := range files {
		p := filepath.Join(data, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink("/etc", filepath.Join(data, "etc-link"))
	return data
}

// rcon records the RCON commands the fake receives; fail makes some fail.
func rcon(e *env, fail map[string]bool) func() []string {
	var mu sync.Mutex
	var got []string
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		c := cmd[len(cmd)-1]
		mu.Lock()
		got = append(got, c)
		mu.Unlock()
		if fail[c] {
			return "", errors.New("rcon failed")
		}
		return "", nil
	}
	return func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), got...) }
}

func (e *env) backupFile(t *testing.T, id int64) string {
	t.Helper()
	var file string
	if err := e.svc.DB.QueryRow(`SELECT file FROM backups WHERE id = ?`, id).Scan(&file); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(e.dataDir, "backups", file)
}

func TestArchiveRootSkipsSymlinksAndExclusions(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	id, err := e.svc.Backup(ctx(), "survie", "manual", "avant Create")
	if err != nil {
		t.Fatal(err)
	}
	path := e.backupFile(t, id)
	if !strings.HasPrefix(filepath.Base(path), "survie-manual-") || !strings.HasSuffix(path, ".tar.zst") {
		t.Fatalf("path = %s", path)
	}
	for _, in := range []string{"world/level.dat", "world/region/r.0.0.mca", "server.properties", "plugins/Essentials/config.yml"} {
		if !archiveHas(t, path, in) {
			t.Errorf("missing %s", in)
		}
	}
	for _, out := range []string{"logs/latest.log", "libraries/x.jar", "versions/26.3/server.jar", "cache/mojang.json", "config/x.json.tmp0123456789ab", "etc-link", "etc-link/passwd"} {
		if archiveHas(t, path, out) {
			t.Errorf("should skip %s", out)
		}
	}
	var note, kind string
	var size int64
	_ = e.svc.DB.QueryRow(`SELECT kind, note, size_bytes FROM backups WHERE id = ?`, id).Scan(&kind, &note, &size)
	st, _ := os.Stat(path)
	if kind != "manual" || note != "avant Create" || size != st.Size() {
		t.Fatalf("kind=%s note=%s size=%d/%d", kind, note, size, st.Size())
	}
	if e.events(t, "backup_done") != 1 {
		t.Fatal("no backup_done event")
	}
}

func TestBackupStoppedServer(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	_ = e.svc.Stop(ctx(), "survie")
	e.svc.Wait()
	cmds := rcon(e, nil)
	if _, err := e.svc.Backup(ctx(), "survie", "manual", ""); err != nil {
		t.Fatal(err)
	}
	if len(cmds()) != 0 {
		t.Fatalf("rcon on a stopped server: %v", cmds())
	}
}

func TestHotBackupSequence(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	cmds := rcon(e, nil)
	if _, err := e.svc.Backup(ctx(), "survie", "auto", ""); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cmds(), ","); got != "save-off,save-all flush,save-on" {
		t.Fatalf("commands = %s", got)
	}
}

func TestHotBackupAlwaysSavesOn(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	cmds := rcon(e, map[string]bool{"save-all flush": true})
	if _, err := e.svc.Backup(ctx(), "survie", "manual", ""); err == nil {
		t.Fatal("no error when save-all fails")
	}
	if got := cmds(); got[len(got)-1] != "save-on" {
		t.Fatalf("commands = %v", got)
	}

	cmds = rcon(e, nil)
	dir := filepath.Join(e.dataDir, "backups", "survie")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.Chmod(dir, 0o500)
	defer func() { _ = os.Chmod(dir, 0o755) }()
	if _, err := e.svc.Backup(ctx(), "survie", "manual", ""); err == nil {
		t.Fatal("no error when the archive cannot be written")
	}
	if got := cmds(); len(got) == 0 || got[len(got)-1] != "save-on" {
		t.Fatalf("commands = %v", got)
	}
	_ = os.Chmod(dir, 0o755)
	leftovers, _ := filepath.Glob(filepath.Join(dir, "*.partial"))
	if len(leftovers) != 0 {
		t.Fatalf("partial files left: %v", leftovers)
	}
	if n := e.events(t, "backup_failed"); n != 2 {
		t.Fatalf("backup_failed events = %d", n)
	}
}

func TestBackupRefusedWhenDiskFull(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	cmds := rcon(e, nil)
	e.svc.DiskUsage = func(string) (uint64, uint64, error) { return 10, 1 << 40, nil }
	if _, err := e.svc.Backup(ctx(), "survie", "manual", ""); !errors.Is(err, servers.ErrDiskFull) {
		t.Fatalf("err = %v", err)
	}
	if len(cmds()) != 0 {
		t.Fatalf("server touched before the space check: %v", cmds())
	}
}

func TestBackupValidation(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	if _, err := e.svc.Backup(ctx(), "survie", "manual", strings.Repeat("é", 201)); fieldErr(t, err).Code != "note_too_long" {
		t.Fatal(err)
	}
	if _, err := e.svc.Backup(ctx(), "nope", "manual", ""); !errors.Is(err, servers.ErrNotFound) {
		t.Fatal(err)
	}
	e.eng.SetHealth("warden-survie", "starting")
	if _, err := e.svc.Backup(ctx(), "survie", "manual", ""); !errors.Is(err, servers.ErrBusy) {
		t.Fatalf("starting: %v", err)
	}
}

func TestRotationOnlyAuto(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	_, _ = e.svc.DB.Exec(`UPDATE servers SET backup_keep = 2 WHERE id = 'survie'`)
	rcon(e, nil)
	var autos []int64
	for _, kind := range []string{"auto", "manual", "auto", "safety", "auto"} {
		id, err := e.svc.Backup(ctx(), "survie", kind, "")
		if err != nil {
			t.Fatal(err)
		}
		if kind == "auto" {
			autos = append(autos, id)
		}
	}
	rows, _ := e.svc.DB.Query(`SELECT kind FROM backups ORDER BY id`)
	var kinds []string
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		kinds = append(kinds, k)
	}
	_ = rows.Close()
	if strings.Join(kinds, ",") != "manual,auto,safety,auto" {
		t.Fatalf("kinds = %v", kinds)
	}
	files, _ := filepath.Glob(filepath.Join(e.dataDir, "backups", "survie", "*.tar.zst"))
	if len(files) != 4 {
		t.Fatalf("files = %v", files)
	}
	_ = autos
}

func TestBackupBlocksLifecycle(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	release := make(chan struct{})
	entered := make(chan struct{})
	e.eng.ExecFunc = func(_ string, cmd []string) (string, error) {
		if cmd[len(cmd)-1] == "save-all flush" {
			close(entered)
			<-release
		}
		return "", nil
	}
	done := make(chan error)
	go func() { _, err := e.svc.Backup(ctx(), "survie", "manual", ""); done <- err }()
	<-entered
	for name, op := range map[string]func() error{
		"stop":     func() error { return e.svc.Stop(ctx(), "survie") },
		"start":    func() error { return e.svc.Start(ctx(), "survie") },
		"restart":  func() error { return e.svc.Restart(ctx(), "survie") },
		"delete":   func() error { return e.svc.Delete(ctx(), "survie", "Survie") },
		"backup":   func() error { _, err := e.svc.Backup(ctx(), "survie", "manual", ""); return err },
		"settings": func() error { _, err := e.svc.UpdateSettings(ctx(), "survie", autostartInput(nil)); return err },
	} {
		if err := op(); !errors.Is(err, servers.ErrBackupRunning) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Stop(ctx(), "survie"); err != nil {
		t.Fatalf("after backup: %v", err)
	}
}

func archiveHasContent(t *testing.T, path, name, content string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	zr, err := zstd.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return false
		}
		if h.Name == name {
			b, _ := io.ReadAll(tr)
			return string(b) == content
		}
	}
}

// If save-on fails the world would stay unsaved: Warden retries, then says so.
func TestHotBackupRetriesSaveOnThenWarns(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	e.svc.Delay = func(time.Duration) <-chan time.Time {
		ch := make(chan time.Time, 1)
		ch <- time.Time{}
		return ch
	}
	cmds := rcon(e, map[string]bool{"save-on": true})
	if _, err := e.svc.Backup(ctx(), "survie", "manual", ""); err != nil {
		t.Fatal(err) // the archive itself is fine
	}
	n := 0
	for _, c := range cmds() {
		if c == "save-on" {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("save-on tries = %d, commands %v", n, cmds())
	}
	if e.events(t, "save_on_failed") != 1 {
		t.Fatal("no save_on_failed event")
	}
}

func TestRotationKeepsUpgrade(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	_, _ = e.svc.DB.Exec(`UPDATE servers SET backup_keep = 1 WHERE id = 'survie'`)
	rcon(e, nil)
	for _, kind := range []string{servers.BackupUpgrade, "auto", "auto"} {
		if _, err := e.svc.Backup(ctx(), "survie", kind, ""); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	_ = e.svc.DB.QueryRow(`SELECT COUNT(*) FROM backups WHERE kind = 'upgrade'`).Scan(&n)
	if n != 1 {
		t.Fatalf("upgrade backups = %d", n)
	}
}
