package fs

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// The tests call trashXDG directly, so they also run on macOS.

func xdgTrash(t *testing.T) (trash, files, infos string) {
	trash = filepath.Join(t.TempDir(), "Trash")
	return trash, filepath.Join(trash, "files"), filepath.Join(trash, "info")
}

// infoPath reads where an info file says its item came from.
func infoPath(t *testing.T, file string) string {
	t.Helper()
	lines := strings.Split(read(t, file), "\n")
	if len(lines) != 4 || lines[0] != "[Trash Info]" || !strings.HasPrefix(lines[2], "DeletionDate=") {
		t.Fatalf("bad info file: %q", lines)
	}
	path, err := url.PathUnescape(strings.TrimPrefix(lines[1], "Path="))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestXDGTrashInfoAndRestore(t *testing.T) {
	for _, name := range []string{"plain.txt", "100% blåbær + mer.txt", "two\nlines", ".env", strings.Repeat("å", 120) + ".txt"} {
		trash, files, infos := xdgTrash(t)
		path := filepath.Join(t.TempDir(), name)
		write(t, path, "x")
		m, err := trashXDG(path, trash)
		if err != nil {
			t.Errorf("%q: %v", name, err)
			continue
		}
		trashed, info := names(t, files), names(t, infos)
		if len(trashed) != 1 || len(info) != 1 || info[0] != trashed[0]+trashInfoExt {
			t.Fatalf("%q: files %q, info %q", name, trashed, info)
		}
		if got := infoPath(t, filepath.Join(infos, info[0])); got != path {
			t.Errorf("info says %q, want %q", got, path)
		}

		if r := restore(t, m); r[0].Err != nil || read(t, path) != "x" {
			t.Errorf("%q: %v", name, r[0].Err)
		}
		if left := names(t, infos); len(left) != 0 {
			t.Errorf("%q: info left behind: %q", name, left)
		}
	}
}

func TestXDGTrashKeepsWhatIsThere(t *testing.T) {
	trash, files, infos := xdgTrash(t)
	tree(t, trash, "files/no-info", "info/no-file.trashinfo")
	write(t, filepath.Join(files, "no-info"), "old")
	write(t, filepath.Join(infos, "no-file.trashinfo"), "old")
	dir := t.TempDir()
	for _, name := range []string{"no-info", "no-file"} {
		write(t, filepath.Join(dir, name), "new")
		if m, err := trashXDG(filepath.Join(dir, name), trash); err != nil || filepath.Base(m.To) == name {
			t.Errorf("%s: %+v, %v", name, m, err)
		}
	}
	if read(t, filepath.Join(files, "no-info")) != "old" || read(t, filepath.Join(infos, "no-file.trashinfo")) != "old" {
		t.Error("something in the trash was replaced")
	}
	if f, i := len(names(t, files)), len(names(t, infos)); f != 3 || i != 3 {
		t.Errorf("%d files and %d info files, want 3 of each", f, i)
	}
}

func TestXDGTrashAtTheSameTime(t *testing.T) {
	trash, files, infos := xdgTrash(t)
	const n = 40
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		path := filepath.Join(t.TempDir(), "same.txt")
		write(t, path, "x")
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := trashXDG(path, trash); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	sources := map[string]bool{}
	for _, info := range names(t, infos) {
		sources[infoPath(t, filepath.Join(infos, info))] = true
	}
	if f := len(names(t, files)); f != n || len(sources) != n {
		t.Errorf("%d files from %d places, want %d of each", f, len(sources), n)
	}
}

func TestXDGTrashFailsCleanly(t *testing.T) {
	trash, files, infos := xdgTrash(t)
	path := filepath.Join(t.TempDir(), "a")
	write(t, path, "x")

	separateDisks(t)
	if _, err := trashXDG(path, trash); err == nil || !strings.Contains(err.Error(), "another disk") {
		t.Errorf("err = %v", err)
	}
	if !exists(path) || len(names(t, infos)) != 0 || len(names(t, files)) != 0 {
		t.Error("the file is gone, or something was left in the trash")
	}

	if os.Getuid() > 0 {
		rename = os.Rename
		os.Chmod(infos, 0500)
		defer os.Chmod(infos, 0700)
		if _, err := trashXDG(path, trash); err == nil || !exists(path) {
			t.Errorf("moved without an info file, err = %v", err)
		}
	}
}

func TestTrashName(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 6e6, time.UTC)
	for n, want := range []string{"a.txt", "a 03.04.05.006.txt", "a 03.04.05.006 2.txt", "a 03.04.05.006 3.txt"} {
		if got := trashName("a.txt", n+1, now); got != want {
			t.Errorf("attempt %d: got %q, want %q", n+1, got, want)
		}
	}
	for _, name := range []string{strings.Repeat("å", 127), "." + strings.Repeat("b", 254), strings.Repeat("x", 250) + ".md"} {
		var tried []string
		for n := 1; n <= 12; n++ {
			got := trashName(name, n, now)
			if len(got)+len(trashInfoExt) > maxNameBytes || !utf8.ValidString(got) || slices.Contains(tried, got) {
				t.Errorf("attempt %d for a long name: %q", n, got)
			}
			tried = append(tried, got)
		}
	}
}

func TestEscapePath(t *testing.T) {
	if got := escapePath("/a b/100%/å\n\xff-_.~"); got != "/a%20b/100%25/%C3%A5%0A%FF-_.~" {
		t.Errorf("got %s", got)
	}
}
