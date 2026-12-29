package fs

import "golang.org/x/sys/unix"

func blockSize(s *unix.Statfs_t) uint64 { return uint64(s.Bsize) }

// fitsMore reports whether more can fit than what's free. When an APFS disk
// fills up, macOS makes room by removing snapshots and the like. How much isn't
// known here. Most other disks on a Mac are external.
func fitsMore(s *unix.Statfs_t) bool {
	return unix.ByteSliceToString(s.Fstypename[:]) == "apfs"
}
