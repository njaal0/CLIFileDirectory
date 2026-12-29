//go:build darwin || linux

package fs

import (
	"math"

	"golang.org/x/sys/unix"
)

// diskFree returns how much more the user can put on the disk that dir is on.
// ok is false if that's unknown.
func diskFree(dir string) (free int64, ok bool) {
	var s unix.Statfs_t
	for {
		err := unix.Statfs(dir, &s)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return 0, false
		}
		break
	}
	block := blockSize(&s)
	// Some disks that aren't real, or are on a network, make up the numbers.
	if s.Blocks == 0 || block == 0 || fitsMore(&s) || s.Bavail > math.MaxInt64/block {
		return 0, false
	}
	return int64(s.Bavail * block), true
}
