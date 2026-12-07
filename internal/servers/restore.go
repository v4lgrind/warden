package servers

import (
	"archive/tar"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Restore errors.
var (
	ErrBackupNotFound = errors.New("servers: backup not found")
	ErrArchiveInvalid = errors.New("servers: archive_invalid")
)

// cleanEntry returns the archive entry's path inside data/, or false if the
// entry could land anywhere else or is not a plain file or folder.
func cleanEntry(h *tar.Header) (string, bool) {
	if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
		return "", false
	}
	if strings.HasPrefix(h.Name, "/") || strings.Contains(h.Name, "\\") {
		return "", false
	}
	name := path.Clean(h.Name)
	if name == "." || name == ".." || strings.HasPrefix(name, "../") {
		return "", false
	}
	return name, true
}

func openArchive(archive string) (*tar.Reader, func(), error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, nil, err
	}
	zr, err := zstd.NewReader(f)
	if err != nil {
		_ = f.Close()
		return nil, nil, ErrArchiveInvalid
	}
	return tar.NewReader(zr), func() { zr.Close(); _ = f.Close() }, nil
}

// checkArchive reads the whole archive and refuses it if any entry is unsafe.
func checkArchive(archive string) error {
	tr, done, err := openArchive(archive)
	if err != nil {
		return err
	}
	defer done()
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrArchiveInvalid
		}
		if _, ok := cleanEntry(h); !ok {
			return ErrArchiveInvalid
		}
		if _, err := io.Copy(io.Discard, tr); err != nil {
			return ErrArchiveInvalid
		}
	}
}

// ExtractInto replaces the content of root (the data folder) with the
// archive. The archive is checked in full before anything is deleted; the
// folders a backup leaves out (logs, caches, downloaded code) are kept.
// Files are created inside root only, never through a link.
func ExtractInto(archive string, root *os.Root, uid, gid int) error {
	if err := checkArchive(archive); err != nil {
		return err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() && slices.Contains(backupExcluded, e.Name()) {
			continue
		}
		if err := root.RemoveAll(e.Name()); err != nil {
			return err
		}
	}
	tr, done, err := openArchive(archive)
	if err != nil {
		return err
	}
	defer done()
	chown := os.Geteuid() == 0
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrArchiveInvalid
		}
		name, ok := cleanEntry(h)
		if !ok {
			return ErrArchiveInvalid
		}
		top, _, _ := strings.Cut(name, "/")
		if slices.Contains(backupExcluded, top) {
			continue
		}
		mode := fs.FileMode(h.Mode).Perm() //nolint:gosec // permission bits only
		if h.Typeflag == tar.TypeDir {
			if err := root.MkdirAll(name, mode|0o700); err != nil {
				return err
			}
		} else {
			if dir := path.Dir(name); dir != "." {
				if err := root.MkdirAll(dir, 0o755); err != nil {
					return err
				}
			}
			f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
			if err != nil {
				return err
			}
			_, err = io.CopyN(f, tr, h.Size)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
		}
		if chown {
			if err := root.Lchown(name, uid, gid); err != nil {
				return err
			}
		}
	}
}

// Restore replaces the server's data with a backup, in the background: the
// server is stopped, its current state saved as a safety backup, the backup
// extracted, and the server started again if it was running.
func (s *Service) Restore(ctx context.Context, id string, backupID int64) error {
	sv, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	var file, kind string
	err = s.DB.QueryRowContext(ctx, `SELECT file, kind FROM backups WHERE id = ? AND server_id = ?`, backupID, id).Scan(&file, &kind)
	if errors.Is(err, sql.ErrNoRows) || kind == BackupDeleted {
		return ErrBackupNotFound
	}
	if err != nil {
		return err
	}
	if err := s.lockBackup(id); err != nil {
		return err
	}
	// Refuse now what would fail after stopping the server: a transition in
	// progress, or no room for the safety backup.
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
	s.record(ctx, "server.restore", id, map[string]any{"backupId": backupID})
	bg := context.WithoutCancel(ctx)
	s.jobs.Add(1)
	go func() {
		defer s.jobs.Done()
		defer s.unlockBackup(id)
		safety, err := s.restore(bg, sv, filepath.Join(s.backupsDir(), file))
		if err != nil {
			s.event(bg, id, EventRestoreFailed, map[string]any{"backupId": backupID, "reason": restoreReason(err)})
			return
		}
		s.event(bg, id, EventRestoreDone, map[string]any{"backupId": backupID, "safetyId": safety})
	}()
	return nil
}

func (s *Service) restore(ctx context.Context, sv Server, archive string) (int64, error) {
	id := sv.ID
	// Refuse a bad archive before touching the server.
	if err := checkArchive(archive); err != nil {
		return 0, err
	}
	st, err := s.Engine.Inspect(ctx, containerName(id))
	if err != nil {
		return 0, err
	}
	wasRunning := st.Running
	if wasRunning {
		s.cancelJob(id)
		s.expectStop(id)
		s.setTransition(id, StateStopping)
		err := s.Engine.Stop(ctx, containerName(id), stopTimeout)
		s.setTransition(id, "")
		if err != nil {
			return 0, err
		}
	}
	// Until extraction starts nothing is lost: on failure, bring back a server
	// that was running.
	relaunch := func(err error) (int64, error) {
		if wasRunning {
			_ = s.launch(ctx, id)
		}
		return 0, err
	}
	safety, err := s.backupLocked(ctx, sv, BackupSafety, "")
	if err != nil {
		return relaunch(err)
	}
	root, err := s.dataRoot(id)
	if err != nil {
		return relaunch(err)
	}
	err = ExtractInto(archive, root, s.Config.Get().Data.UID, s.Config.Get().Data.GID)
	_ = root.Close()
	if err != nil {
		return safety, err
	}
	if wasRunning {
		if err := s.launch(ctx, id); err != nil {
			return safety, err
		}
	}
	return safety, nil
}

// restoreReason turns a restore error into a code the journal can translate.
func restoreReason(err error) string {
	switch {
	case errors.Is(err, ErrArchiveInvalid):
		return "archive_invalid"
	case errors.Is(err, ErrDiskFull):
		return "disk_full"
	case errors.Is(err, ErrBusy):
		return "server_busy"
	case errors.Is(err, ErrImagePull):
		return "image_pull_failed"
	default:
		_, _ = fmt.Fprintf(os.Stderr, "restore: %v\n", err)
		return "restore_failed"
	}
}
