//go:build darwin || linux

package fs

import (
	"bytes"

	"golang.org/x/sys/unix"
)

// copyXattrs copies extended attributes as far as possible. Some are
// protected by the system and can't be set.
func copyXattrs(src, dst string) {
	size, err := unix.Llistxattr(src, nil)
	if err != nil || size == 0 {
		return
	}
	names := make([]byte, size)
	if size, err = unix.Llistxattr(src, names); err != nil {
		return
	}
	for _, name := range bytes.Split(names[:size], []byte{0}) {
		if len(name) == 0 {
			continue
		}
		size, err := unix.Lgetxattr(src, string(name), nil)
		if err != nil {
			continue
		}
		value := make([]byte, size)
		if size > 0 {
			if size, err = unix.Lgetxattr(src, string(name), value); err != nil {
				continue
			}
		}
		_ = unix.Lsetxattr(dst, string(name), value[:size], 0)
	}
}
