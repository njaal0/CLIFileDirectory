package fs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// MoveToTrash moves a file or directory to the user's trash instead of
// deleting it permanently. The result can be used to restore it. macOS doesn't
// let most programs list the Trash, so it can't be found by searching.
func MoveToTrash(path string) (Moved, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Moved{}, err
	}
	if runtime.GOOS == "darwin" {
		return trashMac(path, filepath.Join(home, ".Trash"))
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) { // the standard says to ignore relative paths
		data = filepath.Join(home, ".local", "share")
	}
	return trashLinux(path, filepath.Join(data, "Trash"), os.Getuid())
}

// errOtherDisk means that a rename to the trash wasn't possible.
var errOtherDisk = errors.New("it's on another disk than the trash, so it was left alone")

// trashLinux uses the trash in the home folder if it's on the same disk as
// path, and otherwise the one on path's own disk. Nothing is copied.
//
// If the home trash can't be used and path is on another disk, the error is
// from path's own disk: repairing the home trash wouldn't help.
func trashLinux(path, homeTrash string, uid int) (Moved, error) {
	moved, err := trashXDG(path, homeTrash)
	if errors.Is(err, errOtherDisk) || err != nil && onOtherDisk(path, homeTrash) {
		return trashOnDisk(path, uid)
	}
	return moved, err
}

func trashMac(path, trash string) (Moved, error) {
	if err := os.MkdirAll(trash, 0700); err != nil {
		return Moved{}, err
	}
	now := time.Now()
	for n := 1; ; n++ {
		dest := filepath.Join(trash, trashName(filepath.Base(path), n, now))
		free, err := isFree(dest)
		if err != nil {
			return Moved{}, fmt.Errorf("cannot check the trash: %w", err)
		}
		if free {
			return renameToTrash(path, dest)
		}
	}
}

const (
	trashInfoExt = ".trashinfo"
	maxNameBytes = 255 // on practically all Linux filesystems
)

// trashXDG follows the FreeDesktop standard that Linux file managers share:
// https://specifications.freedesktop.org/trash/latest
//
// Each item in files has an info file that says where it came from. The info
// file is made first and never replaces another. That reserves the name, so
// programs that use the trash at the same time don't overwrite each other.
func trashXDG(path, trash string) (Moved, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return Moved{}, err
	}
	return trashAs(path, trash, path)
}

// trashAs is trashXDG with origin as the place to put in the info file.
func trashAs(path, trash, origin string) (Moved, error) {
	files, infos := filepath.Join(trash, "files"), filepath.Join(trash, "info")
	for _, dir := range []string{files, infos} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return Moved{}, err
		}
	}
	if err := checkNotTrash(path, files, infos); err != nil {
		return Moved{}, err
	}

	now := time.Now()
	content := "[Trash Info]\nPath=" + escapePath(origin) +
		"\nDeletionDate=" + now.Format("2006-01-02T15:04:05") + "\n"
	for n := 1; ; n++ {
		name := trashName(filepath.Base(path), n, now)
		info := filepath.Join(infos, name+trashInfoExt)
		err := createWith(info, content)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return Moved{}, fmt.Errorf("cannot move to trash: %w", withoutPath(err))
		}

		// From here on, the info file is ours to remove if it isn't needed.
		dest := filepath.Join(files, name)
		free, err := isFree(dest) // it could be there without an info file
		if err != nil {
			os.Remove(info)
			return Moved{}, fmt.Errorf("cannot check the trash: %w", err)
		}
		if !free {
			os.Remove(info)
			continue
		}
		moved, err := renameToTrash(path, dest)
		if err != nil {
			os.Remove(info)
			return Moved{}, err
		}
		moved.trashInfo = info
		return moved, nil
	}
}

// checkNotTrash refuses to move the trash, or a folder it's in, into itself.
// The system only stops some of this: the info folder can be moved to files.
func checkNotTrash(path string, dirs ...string) error {
	item, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("cannot move to trash: %w", err)
	}
	if !item.IsDir() {
		return nil
	}
	for _, dir := range dirs {
		inside, err := isInside(item, dir)
		if err != nil {
			return fmt.Errorf("cannot check the trash: %w", err)
		}
		if inside {
			return errors.New("the trash can't be moved into itself")
		}
	}
	return nil
}

func renameToTrash(path, dest string) (Moved, error) {
	if err := rename(path, dest); errors.Is(err, syscall.EXDEV) {
		return Moved{}, errOtherDisk
	} else if err != nil {
		return Moved{}, fmt.Errorf("cannot move to trash: %w", err)
	}
	return RecordMove(path, dest), nil
}

// createWith creates a file that must not exist. It's removed again if its
// content can't be written.
func createWith(path, content string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// withoutPath returns only the reason for an error with a file in the trash.
// The path would make the message too long to show.
func withoutPath(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// trashName returns the name to try the nth time: first the original, then
// with the time added, and then counting up. Long names are shortened to leave
// room for the info file's extension. The info file has the full name.
func trashName(original string, n int, now time.Time) string {
	ext := filepath.Ext(original)
	stem := strings.TrimSuffix(original, ext)
	suffix := ""
	if n > 1 {
		suffix = " " + now.Format("15.04.05.000")
	}
	if n > 2 {
		suffix += fmt.Sprintf(" %d", n-1)
	}

	room := maxNameBytes - len(trashInfoExt) - len(suffix)
	if len(ext) > room/2 { // not a real extension
		stem, ext = original, ""
	}
	if room -= len(ext); len(stem) > room {
		for room > 0 && !utf8.RuneStart(stem[room]) { // don't split a character
			room--
		}
		stem = stem[:room]
	}
	return stem + suffix + ext
}

// escapePath escapes a path as in URLs. It works on bytes, since Linux names
// don't have to be valid text.
func escapePath(path string) string {
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		switch c := path[i]; {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9',
			strings.IndexByte("/-_.~", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
