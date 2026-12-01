package fs

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// identity returns something that tells the file at path apart from one that
// later gets the same inode number. On many Linux filesystems, such as ext4,
// the number of a deleted file can be used again right away.
//
// A file handle has a generation number for exactly that. Not all filesystems
// have handles, so the time the file was created is second best. Without
// either, the result is empty. Symlinks aren't followed.
func identity(path string) string {
	if h, _, err := unix.NameToHandleAt(unix.AT_FDCWD, path, 0); err == nil {
		return fmt.Sprintf("handle %d %x", h.Type(), h.Bytes())
	}
	var s unix.Statx_t
	err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &s)
	if err == nil && s.Mask&unix.STATX_BTIME != 0 {
		return fmt.Sprintf("created %d.%d", s.Btime.Sec, s.Btime.Nsec)
	}
	return ""
}
