//go:build darwin || linux

package fs

import (
	"bytes"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

// keepXattr reports whether an extended attribute belongs to the file itself.
// On Linux, only those starting with "user." do. The system uses the others for
// access control. SELinux labels, for instance, depend on where a file is, and
// a copy with the wrong one can be unreadable to the programs that need it.
func keepXattr(goos, name string) bool {
	return goos != "linux" || strings.HasPrefix(name, "user.")
}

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
		if len(name) == 0 || !keepXattr(runtime.GOOS, string(name)) {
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
