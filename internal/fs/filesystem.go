package fs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/njaal0/CLIFileDirectory/internal/paths"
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
// Folders are sorted by name when sorting by size, since the size of a folder
// itself says nothing about what's in it. reverse turns the order around, but
// directories still come first.
func Sort(entries []Entry, mode SortMode, reverse bool) { SortFolders(entries, mode, reverse, nil) }

// SortFolders is Sort for when it's known how much is in the folders. sizes
// has that by name, and is used when sorting by size. Folders that aren't in it
// count as the smallest. If it's nil, folders are sorted by name.
func SortFolders(entries []Entry, mode SortMode, reverse bool, sizes map[string]int64) {
	size := func(e Entry) int64 {
		if !e.IsDir {
			return e.Size
		}
		if n, ok := sizes[e.Name]; ok {
			return n
		}
		return -1
	}
	folded := make(map[string]string, len(entries))
	for _, e := range entries {
		folded[e.Name] = paths.Fold(e.Name)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		if reverse {
			a, b = b, a
		}
		switch mode {
		case SortModified:
			if !a.ModTime.Equal(b.ModTime) {
				return a.ModTime.After(b.ModTime)
			}
		case SortSize:
			if sizeA, sizeB := size(a), size(b); sizeA != sizeB {
				return sizeA > sizeB
			}
		}
		return naturalLess(folded[a.Name], folded[b.Name])
	})
}

// naturalLess orders text with numbers by their value, so that "note 2" comes
// before "note 10".
func naturalLess(a, b string) bool {
	fullA, fullB := a, b
	for a != "" && b != "" {
		if numA, numB := leadingDigits(a), leadingDigits(b); numA != "" && numB != "" {
			a, b = a[len(numA):], b[len(numB):]
			// Compared as text, since they can be too long for an integer.
			numA, numB = strings.TrimLeft(numA, "0"), strings.TrimLeft(numB, "0")
			if len(numA) != len(numB) {
				return len(numA) < len(numB)
			}
			if numA != numB {
				return numA < numB
			}
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	if a != "" || b != "" {
		return a == ""
	}
	return fullA < fullB // such as "01" and "1"
}

func leadingDigits(s string) string {
	end := 0
	for end < len(s) && '0' <= s[end] && s[end] <= '9' {
		end++
	}
	return s[:end]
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
	case strings.IndexFunc(name, unicode.IsControl) >= 0:
		// Such as a line break, which breaks most lists of files.
		return errors.New("name cannot contain line breaks or other control characters")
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
