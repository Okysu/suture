//go:build linux || darwin

package clipboard

import "golang.org/x/sys/unix"

// freeSpace returns the bytes that can still be written under dir.
func freeSpace(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(min(st.Bavail*uint64(st.Bsize), 1<<62)), nil
}
