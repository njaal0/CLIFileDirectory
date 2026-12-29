package fs

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// onlineOnly reports whether a file's content is only in iCloud or a similar
// service. Reading it would make macOS download it.
func onlineOnly(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Flags&unix.SF_DATALESS != 0
}
