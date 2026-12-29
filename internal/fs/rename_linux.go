package fs

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// renameNew renames from to to, and fails with os.ErrExist if that's taken.
// The check and the rename are one step, unless the disk doesn't support it.
func renameNew(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.ENOTSUP):
		return checkThenRename(from, to)
	}
	return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
}
