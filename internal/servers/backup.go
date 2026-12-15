package servers

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"warden/internal/diskspace"
)

// Backup errors.
var (
	ErrBackupRunning = errors.New("servers: backup or restore running")
	ErrDiskFull      = errors.New("servers: not enough disk space")
)

// Backup kinds.
const (
	BackupAuto    = "auto"
	BackupManual  = "manual"
	BackupSafety  = "safety"
	BackupDeleted = "deleted"
	BackupUpgrade = "upgrade" // before a version change; never rotated
)

const maxNoteLen = 200

// backupExcluded are top-level folders of data/ a backup leaves out: logs,
// caches and downloaded code, all recreated by the server.
var backupExcluded = []string{"logs", "cache", ".cache", "libraries", "versions", ".fabric"}

// tempFile matches the temporary files of mcconfig.WriteFileAtomic.
var tempFile = regexp.MustCompile(`\.tmp[0-9a-f]{12}$`)

func skipInBackup(rel string, d fs.DirEntry) bool {
	if d.IsDir() && !strings.Contains(rel, "/") && slices.Contains(backupExcluded, rel) {
		return true
	}
	return !d.IsDir() && tempFile.MatchString(rel)
}

func (s *Service) backupsDir() string { return filepath.Join(s.DataDir, "backups") }

func (s *Service) diskUsage(path string) (uint64, uint64, error) {
	if s.DiskUsage != nil {
		return s.DiskUsage(path)
	}
	return diskspace.Usage(path)
}

// lockBackup marks a backup or restore under way for the server.
func (s *Service) lockBackup(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.backupBusy[id] {
		return ErrBackupRunning
	}
	if s.backupBusy == nil {
		s.backupBusy = map[string]bool{}
	}
	s.backupBusy[id] = true
	return nil
}

func (s *Service) unlockBackup(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.backupBusy, id)
}

// BackupRunning reports a backup or restore under way for the server.
func (s *Service) BackupRunning(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.backupBusy[id]
}

func (s *Service) checkNotBackingUp(id string) error {
	if s.BackupRunning(id) {
		return ErrBackupRunning
	}
	return nil
}

// Backup archives the server's data folder. An online server keeps running:
// saving is paused (save-off), the world flushed (save-all flush) and saving
// resumed (save-on) whatever happens. Nothing is said in the game chat.
func (s *Service) Backup(ctx context.Context, id, kind, note string) (int64, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return 0, err
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxNoteLen {
		return 0, FieldError{"note", "note_too_long"}
	}
	if err := s.lockBackup(id); err != nil {
		return 0, err
	}
	defer s.unlockBackup(id)
	return s.backupLocked(ctx, sv, kind, note)
}

// saveOnTries: attempts to turn world saving back on after a hot backup.
const saveOnTries = 3

// backupLocked runs a backup; the caller holds the server's backup lock.
func (s *Service) backupLocked(ctx context.Context, sv Server, kind, note string) (int64, error) {
	id := sv.ID
	state, err := s.stateOf(ctx, sv)
	if err != nil {
		return 0, err
	}
	hot := false
	switch state {
	case StateOnline:
		hot = true
	case StateStopped, StateCrashed:
	default:
		return 0, ErrBusy
	}
	if err := s.checkSpace(ctx, id); err != nil {
		return 0, err
	}
	return s.archiveBackup(ctx, sv, kind, note, hot)
}

// archiveBackup writes the backup archive; hot pauses world saving first.
// The caller holds the backup lock and has checked the state and the space.
func (s *Service) archiveBackup(ctx context.Context, sv Server, kind, note string, hot bool) (int64, error) {
	id := sv.ID
	fail := func(err error) (int64, error) {
		s.event(ctx, id, EventBackupFailed, map[string]any{"kind": kind, "reason": err.Error()})
		return 0, err
	}
	if hot {
		name := containerName(id)
		defer s.saveOn(context.WithoutCancel(ctx), id)
		if _, err := s.Engine.Exec(ctx, name, "rcon-cli", "--", "save-off"); err != nil {
			return fail(fmt.Errorf("save-off: %w", err))
		}
		if _, err := s.Engine.Exec(ctx, name, "rcon-cli", "--", "save-all flush"); err != nil {
			return fail(fmt.Errorf("save-all: %w", err))
		}
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = root.Close() }()
	rel := s.backupName(id, kind)
	size, err := ArchiveRoot(root, filepath.Join(s.backupsDir(), rel), skipInBackup)
	if err != nil {
		return fail(err)
	}
	var notev any
	if note != "" {
		notev = note
	}
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO backups(server_id, server_name, kind, file, size_bytes, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, sv.Name, kind, rel, size, notev, s.now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		_ = os.Remove(filepath.Join(s.backupsDir(), rel))
		return fail(err)
	}
	bid, _ := res.LastInsertId()
	if kind != BackupSafety {
		s.event(ctx, id, EventBackupDone, map[string]any{"kind": kind, "backupId": bid, "sizeBytes": size})
	}
	if kind == BackupAuto {
		s.rotate(ctx, id, sv.BackupKeep)
	}
	return bid, nil
}

// backupName returns a free "<id>/<id>-<kind>-<stamp>.tar.zst" under the backups folder.
func (s *Service) backupName(id, kind string) string {
	stamp := s.now().UTC().Format("20060102-150405")
	base := fmt.Sprintf("%s-%s-%s", id, kind, stamp)
	name := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(filepath.Join(s.backupsDir(), id, name+".tar.zst")); errors.Is(err, fs.ErrNotExist) {
			return id + "/" + name + ".tar.zst"
		}
		name = fmt.Sprintf("%s-%d", base, n)
	}
}

// checkSpace refuses a backup the disk cannot hold: the last backup of the
// server plus 20 %, or the data folder's size if there is none yet.
func (s *Service) checkSpace(ctx context.Context, id string) error {
	if err := os.MkdirAll(s.backupsDir(), 0o750); err != nil {
		return err
	}
	var need int64
	err := s.DB.QueryRowContext(ctx, `SELECT size_bytes FROM backups WHERE server_id = ? AND kind != 'deleted' ORDER BY id DESC LIMIT 1`, id).Scan(&need)
	if err != nil {
		need, err = s.dataSize(id)
		if err != nil {
			return err
		}
	}
	need += need / 5
	free, _, err := s.diskUsage(s.backupsDir())
	if err != nil {
		return err
	}
	if free < uint64(need) { //nolint:gosec // sizes are positive
		return ErrDiskFull
	}
	return nil
}

func (s *Service) dataSize(id string) (int64, error) {
	root, err := s.dataRoot(id)
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	var total int64
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != "." && skipInBackup(path, d) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total, err
}

// rotate deletes the oldest automatic backups beyond keep. Manual and safety
// backups are never rotated.
func (s *Service) rotate(ctx context.Context, id string, keep int) {
	if keep < 1 {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, file FROM backups WHERE server_id = ? AND kind = 'auto' ORDER BY id DESC`, id)
	if err != nil {
		return
	}
	type old struct {
		id   int64
		file string
	}
	var drop []old
	for n := 0; rows.Next(); n++ {
		var o old
		if rows.Scan(&o.id, &o.file) == nil && n >= keep {
			drop = append(drop, o)
		}
	}
	_ = rows.Close()
	for _, o := range drop {
		if err := os.Remove(filepath.Join(s.backupsDir(), o.file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM backups WHERE id = ?`, o.id)
	}
}

// saveOn turns world saving back on after a hot backup. Left off, the world
// would only be saved at the next stop: retry, then tell the admin.
func (s *Service) saveOn(ctx context.Context, id string) {
	var err error
	for try := 0; try < saveOnTries; try++ {
		if try > 0 {
			<-s.delay(2 * time.Second)
		}
		if _, err = s.Engine.Exec(ctx, containerName(id), "rcon-cli", "--", "save-on"); err == nil {
			return
		}
	}
	_, _ = fmt.Fprintf(os.Stderr, "save-on %s: %v\n", id, err)
	s.event(ctx, id, EventSaveOnFailed, nil)
}
