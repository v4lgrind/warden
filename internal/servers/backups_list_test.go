package servers_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"warden/internal/servers"
)

func TestListAndDeleteBackups(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	rcon(e, nil)
	a, _ := e.svc.Backup(ctx(), "survie", "manual", "avant Create")
	b, _ := e.svc.Backup(ctx(), "survie", "auto", "")
	list, err := e.svc.ListBackups(ctx(), "survie")
	if err != nil || len(list) != 2 || list[0].ID != b || list[1].Note != "avant Create" || list[1].SizeBytes == 0 {
		t.Fatalf("%+v %v", list, err)
	}
	path := e.backupFile(t, a)
	if err := e.svc.DeleteBackup(ctx(), "survie", a); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("file kept")
	}
	if err := e.svc.DeleteBackup(ctx(), "survie", a); !errors.Is(err, servers.ErrBackupNotFound) {
		t.Fatalf("twice: %v", err)
	}
}

func TestStartBackupRunsInBackground(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	rcon(e, nil)
	if err := e.svc.StartBackup(ctx(), "survie", "note"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if list, _ := e.svc.ListBackups(ctx(), "survie"); len(list) != 1 || list[0].Kind != "manual" {
		t.Fatalf("%+v", list)
	}
	e.svc.DiskUsage = func(string) (uint64, uint64, error) { return 1, 1 << 40, nil }
	if err := e.svc.StartBackup(ctx(), "survie", ""); !errors.Is(err, servers.ErrDiskFull) {
		t.Fatalf("disk full answered upfront: %v", err)
	}
}

func TestOverviewListsDeleted(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	rcon(e, nil)
	_, _ = e.svc.Backup(ctx(), "survie", "auto", "")
	in := valid()
	in.Name, in.Port = "Créatif", 25566
	_, _ = e.svc.Create(ctx(), in)
	e.svc.Wait()
	if err := e.svc.Delete(ctx(), "creatif", "Créatif"); err != nil {
		t.Fatal(err)
	}
	ov, err := e.svc.BackupOverview(ctx())
	if err != nil {
		t.Fatal(err)
	}
	if ov.TotalBytes == 0 || len(ov.Servers) != 1 || ov.Servers[0].ID != "survie" || ov.Servers[0].Count != 1 || ov.Servers[0].LastOK == nil || ov.Servers[0].NextRun == nil {
		t.Fatalf("servers = %+v", ov.Servers)
	}
	if len(ov.Deleted) != 1 || ov.Deleted[0].ServerName != "Créatif" || ov.Deleted[0].Kind != "deleted" || ov.Deleted[0].SizeBytes == 0 {
		t.Fatalf("deleted = %+v", ov.Deleted)
	}
	var autoID int64
	_ = e.svc.DB.QueryRow(`SELECT id FROM backups WHERE kind = 'auto'`).Scan(&autoID)
	if err := e.svc.DeleteArchive(ctx(), autoID); !errors.Is(err, servers.ErrNotDeletedKind) {
		t.Fatalf("auto via archive delete: %v", err)
	}
	if err := e.svc.DeleteArchive(ctx(), ov.Deleted[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestImportOrphanArchives(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.dataDir, "backups", "vieux")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "vieux-deleted-20261101-120000.tar.zst"), []byte("zst"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	if err := e.svc.ImportOrphanArchives(ctx()); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ImportOrphanArchives(ctx()); err != nil {
		t.Fatal(err)
	}
	ov, _ := e.svc.BackupOverview(ctx())
	if len(ov.Deleted) != 1 || ov.Deleted[0].ServerName != "vieux" || ov.Deleted[0].SizeBytes != 3 ||
		!ov.Deleted[0].CreatedAt.Equal(time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", ov.Deleted)
	}
}

func TestBackupStatus(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	st, err := e.svc.BackupStatus(ctx(), "survie")
	if err != nil || st.Spec != "0 4 * * *" || st.Keep != 7 || len(st.NextRuns) != 3 || st.Running || st.TotalBytes == 0 {
		t.Fatalf("%+v %v", st, err)
	}
}

// A new server with a deleted server's name gets a fresh id: it does not
// inherit the old backups, and the old archive stays under "deleted servers".
func TestRecreatedNameDoesNotInheritBackups(t *testing.T) {
	e := newEnv(t)
	running(t, e)
	world(t, e, "survie")
	rcon(e, nil)
	_, _ = e.svc.Backup(ctx(), "survie", "manual", "old world")
	if err := e.svc.Delete(ctx(), "survie", "Survie"); err != nil {
		t.Fatal(err)
	}
	v, err := e.svc.Create(ctx(), valid())
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if v.ID == "survie" {
		t.Fatal("the deleted server's id was reused")
	}
	list, _ := e.svc.ListBackups(ctx(), v.ID)
	if len(list) != 0 {
		t.Fatalf("new server lists %d old backups", len(list))
	}
	ov, _ := e.svc.BackupOverview(ctx())
	if len(ov.Deleted) == 0 {
		t.Fatal("the old archive left the deleted-servers section")
	}
}
