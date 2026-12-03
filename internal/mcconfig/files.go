package mcconfig

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
)

// ErrNotRegular: the name is a symlink, a folder or a special file. The server
// folder belongs to the Minecraft container, so anything but a plain file is
// refused rather than followed.
var ErrNotRegular = errors.New("mcconfig: not a regular file")

// Every function here works inside an *os.Root opened on the server's data
// folder: names are relative to it, and no path (symlinked folders included)
// can lead outside it.

// regular returns the file's info if name is a plain file.
func regular(root *os.Root, name string) (fs.FileInfo, error) {
	st, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	return st, nil
}

// ReadFile reads a plain file inside root. A missing file gives fs.ErrNotExist.
func ReadFile(root *os.Root, name string) ([]byte, error) {
	if _, err := regular(root, name); err != nil {
		return nil, err
	}
	return root.ReadFile(name)
}

// WriteFileAtomic replaces name with content: the previous version is kept as
// name.bak, the new one is written to a temporary file, flushed and renamed so
// the server never reads a half-written file. File mode is preserved. Both the
// file and its .bak are replaced by rename, never written through, so a
// symlink planted in their place is replaced instead of followed.
func WriteFileAtomic(root *os.Root, name string, content []byte) error {
	mode := os.FileMode(0o644)
	st, err := regular(root, name)
	switch {
	case err == nil:
		mode = st.Mode().Perm()
		old, err := root.ReadFile(name)
		if err != nil {
			return err
		}
		if err := replace(root, name+".bak", old, mode); err != nil {
			return err
		}
	case errors.Is(err, fs.ErrNotExist):
		if dir := path.Dir(name); dir != "." {
			if err := root.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		}
	default:
		return err
	}
	return replace(root, name, content, mode)
}

// replace writes content to a new temporary file beside name, then renames it over name.
func replace(root *os.Root, name string, content []byte, mode os.FileMode) error {
	var suffix [6]byte
	_, _ = rand.Read(suffix[:])
	tmp := name + ".tmp" + hex.EncodeToString(suffix[:])
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil { // OpenFile's mode goes through the umask
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
