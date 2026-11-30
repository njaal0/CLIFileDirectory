package fs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Entry is a directory entry with the metadata the UI needs, loaded once per
// directory read so rendering never has to touch the disk.
type Entry struct {
	Name      string
	IsDir     bool // true for directories and symlinks pointing at directories
	IsSymlink bool
	Size      int64
	ModTime   time.Time
	Mode      os.FileMode
}

// IsHidden reports whether the entry is a dotfile.
func (e Entry) IsHidden() bool { return strings.HasPrefix(e.Name, ".") }

// SortMode controls entry ordering. Directories are always listed first.
type SortMode int

const (
	SortName SortMode = iota
	SortModified
	SortSize
)

func (s SortMode) String() string {
	switch s {
	case SortModified:
		return "modified"
	case SortSize:
		return "size"
	default:
		return "name"
	}
}

// ParseSort is the opposite of String. Unknown values sort by name.
func ParseSort(s string) SortMode {
	for _, mode := range []SortMode{SortModified, SortSize} {
		if s == mode.String() {
			return mode
		}
	}
	return SortName
}

// Next cycles to the following sort mode.
func (s SortMode) Next() SortMode { return (s + 1) % 3 }

// ListEntries reads a directory and returns its entries with metadata.
func ListEntries(path string) ([]Entry, error) {
	dirEntries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		e := Entry{Name: de.Name(), IsDir: de.IsDir()}
		if info, err := de.Info(); err == nil {
			e.Size = info.Size()
			e.ModTime = info.ModTime()
			e.Mode = info.Mode()
			if info.Mode()&os.ModeSymlink != 0 {
				e.IsSymlink = true
				if target, err := os.Stat(filepath.Join(path, de.Name())); err == nil {
					e.IsDir = target.IsDir()
				}
			}
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// Sort orders entries in place: directories first, then by the given mode.
func Sort(entries []Entry, mode SortMode) {
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		switch mode {
		case SortModified:
			if !a.ModTime.Equal(b.ModTime) {
				return a.ModTime.After(b.ModTime)
			}
		case SortSize:
			if a.Size != b.Size {
				return a.Size > b.Size
			}
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
}

// ValidateName rejects names that would escape the current directory.
func ValidateName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("name cannot be empty")
	case name == "." || name == "..":
		return errors.New("invalid name")
	case strings.ContainsRune(name, os.PathSeparator):
		return errors.New("name cannot contain " + string(os.PathSeparator))
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func CreateDir(path string) error {
	if exists(path) {
		return fmt.Errorf("%q already exists", filepath.Base(path))
	}
	return os.Mkdir(path, 0755)
}

func CreateFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("%q already exists", filepath.Base(path))
		}
		return err
	}
	return f.Close()
}

func RenameEntry(oldPath, newPath string) error {
	if oldPath == newPath {
		return nil
	}
	taken, err := nameTaken(oldPath, newPath)
	if err != nil {
		return err
	}
	if taken {
		return fmt.Errorf("%q already exists", filepath.Base(newPath))
	}
	return os.Rename(oldPath, newPath)
}

// nameTaken reports whether newPath belongs to an entry other than oldPath.
//
// On case-insensitive filesystems "readme" and "README" are one entry, and
// renaming between them is fine. On case-sensitive ones they can be two, and
// renaming would destroy one of them.
func nameTaken(oldPath, newPath string) (bool, error) {
	newInfo, err := os.Lstat(newPath)
	if os.IsNotExist(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	oldInfo, err := os.Lstat(oldPath)
	if err != nil {
		return false, err
	}
	if !os.SameFile(oldInfo, newInfo) {
		return true, nil
	}

	// Same file: either another spelling of one name, or a hard link with a
	// name of its own. Only the directory listing can tell them apart.
	siblings, err := os.ReadDir(filepath.Dir(newPath))
	if err != nil {
		return false, err
	}
	oldName, newName := filepath.Base(oldPath), filepath.Base(newPath)
	for _, s := range siblings {
		if s.Name() != oldName && strings.EqualFold(s.Name(), newName) {
			return true, nil
		}
	}
	return false, nil
}

// MoveToTrash moves a file or directory to the user's trash instead of
// deleting it permanently. The result can be used to restore it. macOS doesn't
// let most programs list the Trash, so it can't be found by searching.
func MoveToTrash(path string) (Moved, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Moved{}, err
	}

	var trashDir, infoDir string
	if runtime.GOOS == "darwin" {
		trashDir = filepath.Join(home, ".Trash")
	} else {
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		trashDir = filepath.Join(base, "Trash", "files")
		infoDir = filepath.Join(base, "Trash", "info")
		if err := os.MkdirAll(infoDir, 0700); err != nil {
			return Moved{}, err
		}
	}
	if err := os.MkdirAll(trashDir, 0700); err != nil {
		return Moved{}, err
	}

	original := filepath.Base(path)
	ext := filepath.Ext(original)
	stem := strings.TrimSuffix(original, ext) + " " + time.Now().Format("15.04.05.000")
	name := original
	for n := 1; ; n++ {
		free, err := isFree(filepath.Join(trashDir, name))
		if err != nil {
			return Moved{}, fmt.Errorf("cannot check the trash: %w", err)
		}
		if free {
			break
		}
		// First add the time, and then count up if even that is taken.
		if name = stem + ext; n > 1 {
			name = fmt.Sprintf("%s %d%s", stem, n, ext)
		}
	}
	dest := filepath.Join(trashDir, name)

	if err := os.Rename(path, dest); err != nil {
		return Moved{}, fmt.Errorf("cannot move to trash: %w", err)
	}
	moved := RecordMove(path, dest)

	if infoDir != "" {
		info := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
			path, time.Now().Format("2006-01-02T15:04:05"))
		moved.trashInfo = filepath.Join(infoDir, name+".trashinfo")
		_ = os.WriteFile(moved.trashInfo, []byte(info), 0600)
	}
	return moved, nil
}

// Reasons ReadPreview can't show a file, besides ordinary I/O errors.
var (
	ErrNotRegular = errors.New("not a regular file")
	ErrBinary     = errors.New("binary file")
)

// previewBytes is how much of a file ReadPreview reads at most.
const previewBytes = 256 * 1024

// ReadPreview returns up to maxLines lines of a text file, and whether that
// left anything out. Symlinks are followed. Pipes, sockets and devices are
// rejected with ErrNotRegular before being opened, since merely opening one
// can block forever.
func ReadPreview(path string, maxLines int) (lines []string, truncated bool, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, ErrNotRegular
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()

	// One extra byte shows whether there is more.
	buf := make([]byte, previewBytes+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, false, err
	}
	if truncated = n > previewBytes; truncated {
		n = previewBytes
	}
	buf = buf[:n]

	if bytes.IndexByte(buf, 0) >= 0 {
		return nil, false, ErrBinary
	}
	// The read may have cut a multi-byte rune in half; drop up to 3 trailing
	// bytes before deciding the content isn't UTF-8 text.
	for i := 0; i < utf8.UTFMax-1 && len(buf) > 0 && !utf8.Valid(buf); i++ {
		buf = buf[:len(buf)-1]
	}
	if !utf8.Valid(buf) {
		return nil, false, ErrBinary
	}

	text := strings.ReplaceAll(string(buf), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\t", "    ")
	// Neutralise control characters (e.g. ANSI escapes) so file contents
	// can't mess with the terminal.
	text = strings.Map(func(r rune) rune {
		if r == '\n' || (r >= 0x20 && r != 0x7f && !(r >= 0x80 && r < 0xa0)) {
			return r
		}
		return '·'
	}, text)
	if !truncated {
		// A line break at the end doesn't start another line.
		text = strings.TrimSuffix(text, "\n")
	}
	lines = strings.Split(text, "\n")
	if len(lines) > maxLines {
		lines, truncated = lines[:maxLines], true
	}
	return lines, truncated, nil
}
