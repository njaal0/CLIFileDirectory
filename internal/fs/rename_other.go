//go:build !darwin && !linux

package fs

// renameNew renames from to to, and fails with os.ErrExist if that's taken.
func renameNew(from, to string) error { return checkThenRename(from, to) }
