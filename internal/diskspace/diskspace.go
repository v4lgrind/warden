// Package diskspace tells how much room is left on a filesystem.
package diskspace

import "syscall"

// Usage returns the bytes available to Warden and the total size of the
// filesystem holding path.
func Usage(path string) (free, total uint64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	bs := uint64(st.Bsize) //nolint:gosec // block size is positive
	return st.Bavail * bs, st.Blocks * bs, nil
}
