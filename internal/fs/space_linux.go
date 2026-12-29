package fs

import "golang.org/x/sys/unix"

func blockSize(s *unix.Statfs_t) uint64 {
	if s.Frsize > 0 {
		return uint64(s.Frsize)
	}
	return uint64(s.Bsize)
}

// fitsMore reports whether more can fit than what's free, since the filesystem
// may compress what's written to it. Fedora sets up btrfs to do that.
func fitsMore(s *unix.Statfs_t) bool {
	switch uint32(s.Type) { // it's signed on some processors
	case unix.BTRFS_SUPER_MAGIC, 0x2fc12fc1 /* ZFS */, 0xca451a4e /* bcachefs */ :
		return true
	}
	return false
}
