//go:build !windows

package forkretention

import "golang.org/x/sys/unix"

// freeDiskBytes returns the bytes available to an unprivileged user on the
// file system holding path.
func freeDiskBytes(path string) (uint64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:gosec,unconvert // field types differ per OS
}
