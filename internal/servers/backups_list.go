package servers

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// ErrNotDeletedKind: only archives of deleted servers are erased from the overview.
var ErrNotDeletedKind = errors.New("servers: not a deleted server's archive")

// BackupInfo is one stored backup.
type BackupInfo struct {
	ID                   int64
	ServerID, ServerName string
	Kind, Note, File     string
	SizeBytes            int64
	CreatedAt            time.Time
}

// BackupStatus is what a server's Backups tab shows besides the list.
type BackupStatus struct {
	Spec                  string
	Keep                  int
	NextRuns              []time.Time
	FreeBytes, TotalBytes uint64
	Running               bool
}

// ServerBackups sums up the backups of one server.
type ServerBackups struct {
	ID, Name  string
	Count     int
	SizeBytes int64
	LastOK    *time.Time
	NextRun   *time.Time
}

// Overview is the global Backups page.
type Overview struct {
	FreeBytes, TotalBytes uint64
	Servers               []ServerBackups
	// Deleted: backups left by servers that no longer exist.
	Deleted []BackupInfo
}

const selectBackup = `SELECT id, server_id, server_name, kind, COALESCE(note, ''), file, size_bytes, created_at FROM backups`

func scanBackup(row interface{ Scan(...any) error }) (BackupInfo, error) {
	var b BackupInfo
	var at string
	err := row.Scan(&b.ID, &b.ServerID, &b.ServerName, &b.Kind, &b.Note, &b.File, &b.SizeBytes, &at)
	b.CreatedAt, _ = time.Parse(time.RFC3339Nano, at)
	return b, err
}

func (s *Service) queryBackups(ctx context.Context, where string, args ...any) ([]BackupInfo, error) {
	rows, err := s.DB.QueryContext(ctx, selectBackup+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []BackupInfo{}
	for rows.Next() {
		b, err := scanBackup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ListBackups lists a server's backups, newest first.
func (s *Service) ListBackups(ctx context.Context, id string) ([]BackupInfo, error) {
	if _, err := s.load(ctx, id); err != nil {
		return nil, err
	}
	return s.queryBackups(ctx, `WHERE server_id = ? AND kind != 'deleted' ORDER BY id DESC`, id)
}

// BackupStatus returns the schedule, the disk space and whether a backup runs.
func (s *Service) BackupStatus(ctx context.Context, id string) (BackupStatus, error) {
	sv, err := s.load(ctx, id)
	if err != nil {
		return BackupStatus{}, err
	}
	st := BackupStatus{Spec: sv.BackupSchedule, Keep: sv.BackupKeep, Running: s.BackupRunning(id),
		NextRuns: NextRuns(sv.BackupSchedule, s.now().In(s.location()), 3)}
	_ = os.MkdirAll(s.backupsDir(), 0o750)
	st.FreeBytes, st.TotalBytes, _ = s.diskUsage(s.backupsDir())
	return st, nil
}

// StartBackup checks a manual backup can run, then runs it in the background.
func (s *Service) StartBackup(ctx context.Context, id, note string) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if len([]rune(note)) > maxNoteLen {
		return FieldError{"note", "note_too_long"}
	}
	if err := s.lockBackup(id); err != nil {
		return err
	}
	state, err := s.stateOf(ctx, sv)
	if err == nil && state != StateOnline && state != StateStopped && state != StateCrashed {
		err = ErrBusy
	}
	if err == nil {
		err = s.checkSpace(ctx, id)
	}
	if err != nil {
		s.unlockBackup(id)
		return err
	}
	s.record(ctx, "server.backup", id, map[string]any{"note": note})
	bg := context.WithoutCancel(ctx)
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer s.unlockBackup(id)
		_, _ = s.backupLocked(bg, sv, BackupManual, note)
	}()
	return nil
}

// DeleteBackup erases one backup of a server.
func (s *Service) DeleteBackup(ctx context.Context, id string, backupID int64) error {
	if _, err := s.load(ctx, id); err != nil {
		return err
	}
	b, err := s.backupByID(ctx, backupID)
	if err != nil || b.ServerID != id || b.Kind == BackupDeleted {
		return ErrBackupNotFound
	}
	if err := s.removeBackup(ctx, b); err != nil {
		return err
	}
	s.record(ctx, "server.backup_delete", id, map[string]any{"backupId": backupID, "kind": b.Kind})
	return nil
}

// DeleteArchive erases a backup left by a deleted server.
func (s *Service) DeleteArchive(ctx context.Context, backupID int64) error {
	b, err := s.backupByID(ctx, backupID)
	if err != nil {
		return ErrBackupNotFound
	}
	if _, err := s.load(ctx, b.ServerID); err == nil {
		return ErrNotDeletedKind
	}
	if err := s.removeBackup(ctx, b); err != nil {
		return err
	}
	s.record(ctx, "backup.delete_archive", b.ServerID, map[string]any{"backupId": backupID, "name": b.ServerName})
	return nil
}

// BackupFile returns a backup and its path, for downloading.
func (s *Service) BackupFile(ctx context.Context, backupID int64) (BackupInfo, string, error) {
	b, err := s.backupByID(ctx, backupID)
	if err != nil {
		return BackupInfo{}, "", ErrBackupNotFound
	}
	return b, filepath.Join(s.backupsDir(), filepath.FromSlash(b.File)), nil
}

func (s *Service) backupByID(ctx context.Context, backupID int64) (BackupInfo, error) {
	return scanBackup(s.DB.QueryRowContext(ctx, selectBackup+` WHERE id = ?`, backupID))
}

func (s *Service) removeBackup(ctx context.Context, b BackupInfo) error {
	if err := os.Remove(filepath.Join(s.backupsDir(), filepath.FromSlash(b.File))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM backups WHERE id = ?`, b.ID)
	return err
}

// BackupOverview sums up backups per server, disk space, and the archives of deleted servers.
func (s *Service) BackupOverview(ctx context.Context) (Overview, error) {
	var ov Overview
	_ = os.MkdirAll(s.backupsDir(), 0o750)
	ov.FreeBytes, ov.TotalBytes, _ = s.diskUsage(s.backupsDir())
	rows, err := s.DB.QueryContext(ctx, `SELECT s.id, s.name, s.backup_schedule,
		COUNT(b.id), COALESCE(SUM(b.size_bytes), 0), MAX(b.created_at)
		FROM servers s LEFT JOIN backups b ON b.server_id = s.id AND b.kind != 'deleted'
		GROUP BY s.id ORDER BY s.name`)
	if err != nil {
		return ov, err
	}
	ov.Servers = []ServerBackups{}
	now := s.now().In(s.location())
	for rows.Next() {
		var sb ServerBackups
		var spec string
		var last sql.NullString
		if err := rows.Scan(&sb.ID, &sb.Name, &spec, &sb.Count, &sb.SizeBytes, &last); err != nil {
			_ = rows.Close()
			return ov, err
		}
		if t, err := time.Parse(time.RFC3339Nano, last.String); last.Valid && err == nil {
			sb.LastOK = &t
		}
		if next := NextRuns(spec, now, 1); len(next) == 1 {
			sb.NextRun = &next[0]
		}
		ov.Servers = append(ov.Servers, sb)
	}
	if err := rows.Close(); err != nil {
		return ov, err
	}
	ov.Deleted, err = s.queryBackups(ctx, `WHERE server_id NOT IN (SELECT id FROM servers) ORDER BY id DESC`)
	return ov, err
}

var orphanArchive = regexp.MustCompile(`^(.+)-deleted-(\d{8}-\d{6})\.tar\.zst$`)

// ImportOrphanArchives lists the archives of servers deleted before J3, which
// have no row yet.
func (s *Service) ImportOrphanArchives(ctx context.Context) error {
	dirs, err := os.ReadDir(s.backupsDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(s.backupsDir(), d.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			m := orphanArchive.FindStringSubmatch(f.Name())
			if m == nil || !f.Type().IsRegular() {
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			at, err := time.Parse("20060102-150405", m[2])
			if err != nil {
				continue
			}
			_, err = s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO backups(server_id, server_name, kind, file, size_bytes, created_at)
				VALUES (?, ?, 'deleted', ?, ?, ?)`, d.Name(), d.Name(), d.Name()+"/"+f.Name(), info.Size(), at.UTC().Format(time.RFC3339Nano))
			if err != nil {
				return err
			}
		}
	}
	return nil
}
