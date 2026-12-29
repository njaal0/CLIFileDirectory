package fs

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// mountID returns something that's the same for all folders on a mount.
//
// Device numbers alone don't work: a bind mount has the same one as the disk
// it's from, and a btrfs subvolume has its own without being a mount. They're
// only used before Linux 5.8, which has no mount numbers.
func mountID(path string) (string, error) {
	var s unix.Statx_t
	err := unix.Statx(unix.AT_FDCWD, path, 0, unix.STATX_MNT_ID, &s)
	if err == nil && s.Mask&unix.STATX_MNT_ID != 0 {
		return fmt.Sprint("mount ", s.Mnt_id), nil
	}
	return deviceID(path)
}
