package fs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, de := range des {
		out = append(out, de.Name())
	}
	return out
}

func caseSensitive(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "probe"), "")
	return !exists(filepath.Join(dir, "PROBE"))
}

func TestRename(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, "A")
	if err := RenameEntry(a, b); err != nil {
		t.Fatal(err)
	}
	if exists(a) || read(t, b) != "A" {
		t.Error("file was not moved to its new name")
	}
}

func TestRenameRefusesToOverwrite(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, "A")
	write(t, b, "B")
	if err := RenameEntry(a, b); err == nil {
		t.Error("expected an error")
	}
	if read(t, a) != "A" || read(t, b) != "B" {
		t.Error("files changed")
	}
}

func TestRenameCaseOnly(t *testing.T) {
	// Works on both kinds of filesystem: there is only one file.
	dir := t.TempDir()
	write(t, filepath.Join(dir, "readme"), "x")
	if err := RenameEntry(filepath.Join(dir, "readme"), filepath.Join(dir, "README")); err != nil {
		t.Fatal(err)
	}
	if got := names(t, dir); len(got) != 1 || got[0] != "README" {
		t.Errorf("got %v, want [README]", got)
	}
}

func TestRenameCaseOnlyRefusesToOverwriteSeparateFile(t *testing.T) {
	if !caseSensitive(t) {
		t.Skip("needs a case-sensitive filesystem")
	}
	dir := t.TempDir()
	lower, upper := filepath.Join(dir, "readme"), filepath.Join(dir, "README")
	write(t, lower, "lower")
	write(t, upper, "upper")
	if err := RenameEntry(lower, upper); err == nil {
		t.Error("expected an error")
	}
	if got := names(t, dir); len(got) != 2 {
		t.Fatalf("a file was lost, left with %v", got)
	}
	if read(t, lower) != "lower" || read(t, upper) != "upper" {
		t.Error("file contents changed")
	}
}

func TestRenameOntoHardLinkIsAConflict(t *testing.T) {
	// Hard links are the same file under two separate names, so os.SameFile
	// alone can't tell them apart from a case-only rename.
	pairs := [][2]string{{"a", "b"}}
	if caseSensitive(t) {
		pairs = append(pairs, [2]string{"readme", "README"})
	}
	for _, p := range pairs {
		dir := t.TempDir()
		from, to := filepath.Join(dir, p[0]), filepath.Join(dir, p[1])
		write(t, from, "x")
		if err := os.Link(from, to); err != nil {
			t.Skip("hard links not supported:", err)
		}
		if err := RenameEntry(from, to); err == nil {
			t.Errorf("%v: expected an error", p)
		}
		if got := names(t, dir); len(got) != 2 {
			t.Errorf("%v: left with %v", p, got)
		}
	}
}

func TestCreateRefusesToOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	write(t, path, "keep")
	if CreateFile(path) == nil || CreateDir(path) == nil {
		t.Error("expected errors for an existing name")
	}
	if read(t, path) != "keep" {
		t.Error("existing file was changed")
	}
}

func TestValidateName(t *testing.T) {
	for _, name := range []string{"", "  ", ".", "..", "a" + string(os.PathSeparator) + "b", "a\nb", "a\tb", "a\rb", "a\x00b", "a\x1b[31m", "a\u0085b"} {
		if ValidateName(name) == nil {
			t.Errorf("%q should be rejected", name)
		}
	}
	for _, name := range []string{"a", ".env", "ny mappe", "blåbær"} {
		if err := ValidateName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func trashDir(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, ".Trash")
	}
	return filepath.Join(home, ".local", "share", "Trash", "files")
}

func TestMoveToTrashKeepsFolderContents(t *testing.T) {
	trash := trashDir(t)
	dir := filepath.Join(t.TempDir(), "folder")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "inner"), "x")
	if _, err := MoveToTrash(dir); err != nil {
		t.Fatal(err)
	}
	if exists(dir) || read(t, filepath.Join(trash, "folder", "inner")) != "x" {
		t.Error("folder was not moved intact")
	}
}

func TestMoveToTrashNeverOverwrites(t *testing.T) {
	trash := trashDir(t)
	path := filepath.Join(t.TempDir(), "notes.txt")
	const n = 50 // fast enough that several land in the same millisecond
	for i := 0; i < n; i++ {
		write(t, path, strings.Repeat("x", i))
		if _, err := MoveToTrash(path); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(names(t, trash)); got != n {
		t.Errorf("trash holds %d files, want %d", got, n)
	}
}

func TestSortPutsDirsFirst(t *testing.T) {
	now := time.Now()
	entries := func() []Entry {
		return []Entry{
			{Name: "b", Size: 1, ModTime: now},
			{Name: "A", Size: 9, ModTime: now.Add(-time.Hour)},
			{Name: "z", IsDir: true},
		}
	}
	for mode, want := range map[SortMode]string{SortName: "zAb", SortModified: "zbA", SortSize: "zAb"} {
		es := entries()
		Sort(es, mode, false)
		if got := es[0].Name + es[1].Name + es[2].Name; got != want {
			t.Errorf("%s: got %s, want %s", mode, got, want)
		}
	}
}

func TestListEntriesSymlinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "real"), 0755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"good": "real", "broken": "missing"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skip("symlinks not supported:", err)
		}
	}
	entries, err := ListEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if wantDir := e.Name != "broken"; e.IsDir != wantDir {
			t.Errorf("%s: IsDir = %v", e.Name, e.IsDir)
		}
	}
	if len(entries) != 3 {
		t.Errorf("got %d entries, want 3", len(entries))
	}
}

func TestReadPreview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")

	write(t, path, "a\tb\r\n\x1b[31mred\nthird")
	lines, truncated, err := ReadPreview(path, 2)
	if err != nil || !truncated {
		t.Fatal(truncated, err)
	}
	if got := strings.Join(lines, "|"); got != "a    b|·[31mred" {
		t.Errorf("got %q", got)
	}

	// A multi-byte character cut in half by the read limit is still text.
	write(t, path, "x"+strings.Repeat("å", previewBytes))
	if _, truncated, err := ReadPreview(path, 1); err != nil || !truncated {
		t.Errorf("long UTF-8 file: truncated %v, %v", truncated, err)
	}

	for _, content := range []string{"a\x00b", "bad \xff\xfe bytes in the middle"} {
		write(t, path, content)
		if _, _, err := ReadPreview(path, 1); !errors.Is(err, ErrBinary) {
			t.Errorf("%q: got %v, want ErrBinary", content, err)
		}
	}

	if _, _, err := ReadPreview(path+"-missing", 1); !os.IsNotExist(err) {
		t.Errorf("missing file: got %v", err)
	}
}

func TestPreviewLineCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	for content, want := range map[string]int{"a\nb\n": 2, "a\nb": 2, "a\n\n": 2, "": 1} {
		write(t, path, content)
		if lines, truncated, _ := ReadPreview(path, 2); len(lines) != want || truncated {
			t.Errorf("%q: %d lines, truncated %v", content, len(lines), truncated)
		}
	}
}

func TestParseSort(t *testing.T) {
	for _, mode := range []SortMode{SortName, SortModified, SortSize} {
		if ParseSort(mode.String()) != mode {
			t.Errorf("%s doesn't survive saving", mode)
		}
	}
	if ParseSort("nonsense") != SortName {
		t.Error("unknown values should sort by name")
	}
}

func TestSortNumbersByValue(t *testing.T) {
	want := []string{
		"01", "1", "2", "10", "99999999999999999999998", "99999999999999999999999",
		"note", "note 1.txt", "note 2.txt", "Note 10.txt", "note 10b.txt", "v1.2.9", "v1.2.10",
	}
	var es []Entry
	for i := len(want) - 1; i >= 0; i-- {
		es = append(es, Entry{Name: want[i]})
	}
	Sort(es, SortName, false)
	for i, e := range es {
		if e.Name != want[i] {
			t.Errorf("%d: got %q, want %q", i, e.Name, want[i])
		}
	}
}

func TestSortBySizeIgnoresFolderSize(t *testing.T) {
	es := []Entry{
		{Name: "small", Size: 1}, {Name: "large", Size: 5},
		{Name: "b", IsDir: true, Size: 9000}, {Name: "a", IsDir: true, Size: 96},
	}
	Sort(es, SortSize, false)
	got := ""
	for _, e := range es {
		got += e.Name + " "
	}
	if got != "a b large small " {
		t.Errorf("got %s", got)
	}
}

func TestSortReversed(t *testing.T) {
	now := time.Now()
	for mode, want := range map[SortMode]string{
		SortName:     "b a file10 file2 file1 ",
		SortModified: "a b file10 file1 file2 ",
		SortSize:     "b a file2 file10 file1 ", // folders by name
	} {
		es := []Entry{
			{Name: "file1", Size: 9, ModTime: now.Add(-time.Hour)},
			{Name: "file2", Size: 1, ModTime: now},
			{Name: "file10", Size: 5, ModTime: now.Add(-2 * time.Hour)},
			{Name: "a", IsDir: true, Size: 1, ModTime: now.Add(-time.Hour)},
			{Name: "b", IsDir: true, Size: 2, ModTime: now},
		}
		Sort(es, mode, true)
		got := ""
		for _, e := range es {
			got += e.Name + " "
		}
		if got != want {
			t.Errorf("%s: got %s, want %s", mode, got, want)
		}
	}
}

func TestSortFoldersBySize(t *testing.T) {
	entries := []Entry{{Name: "small", IsDir: true}, {Name: "f", Size: 1 << 40}, {Name: "link", IsDir: true}, {Name: "big", IsDir: true}, {Name: "also", IsDir: true}}
	sizes := map[string]int64{"small": 1, "big": 9, "also": 1}
	for _, test := range []struct {
		mode    SortMode
		reverse bool
		sizes   map[string]int64
		want    string
	}{
		{SortSize, false, sizes, "big also small link f "},
		{SortSize, true, sizes, "link small also big f "},
		{SortSize, false, nil, "also big link small f "},
		{SortName, false, sizes, "also big link small f "},
	} {
		SortFolders(entries, test.mode, test.reverse, test.sizes)
		got := ""
		for _, e := range entries {
			got += e.Name + " "
		}
		if got != test.want {
			t.Errorf("%s, reversed %v: got %s, want %s", test.mode, test.reverse, got, test.want)
		}
	}
}
