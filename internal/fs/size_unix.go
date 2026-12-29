//go:build unix

package fs

import (
	"os"
	"syscall"
)

// fileID is the same for all names of one file or folder.
type fileID struct{ dev, ino uint64 }

// idOf returns the identity of a file and how many hard links it has. ok is
// false if the disk doesn't say.
func idOf(info os.FileInfo) (id fileID, links uint64, ok bool) {
	stat, isStat := info.Sys().(*syscall.Stat_t)
	if !isStat || stat.Ino == 0 {
		return fileID{}, 0, false
	}
	return fileID{uint64(stat.Dev), uint64(stat.Ino)}, uint64(stat.Nlink), true
}

// leastSpace returns the least a copy of a file is sure to need. Sparse and
// compressed files take up less than their length.
func leastSpace(info os.FileInfo) int64 {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		return min(info.Size(), int64(stat.Blocks)*512)
	}
	return 0
}
