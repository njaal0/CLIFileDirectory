package fs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func find(t *testing.T, root string, hidden bool, limit int) ([]string, FindStatus) {
	t.Helper()
	f := StartFind(root, hidden, limit)
	var out []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		found, status := f.Drain()
		for _, x := range found {
			out = append(out, filepath.ToSlash(x.Rel))
		}
		if status.Done {
			return out, status
		}
	}
	t.Fatal("search didn't finish")
	return nil, FindStatus{}
}

func tree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		write(t, path, "")
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a/deep/x", "b", "node_modules/pkg/y", ".hidden/z", ".git/config")
	if err := os.Symlink(root, filepath.Join(root, "loop")); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	got, status := find(t, root, false, 100)
	// Closest first; node_modules is listed but not searched, and the link
	// back to the root isn't followed.
	if want := []string{"a", "b", "loop", "node_modules", "a/deep", "a/deep/x"}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if status.Truncated || status.Unreadable != 0 {
		t.Errorf("status %+v", status)
	}

	got, _ = find(t, root, true, 100)
	if !slices.Contains(got, ".hidden/z") || slices.Contains(got, ".git/config") {
		t.Errorf("with hidden files: %v", got)
	}
}

func TestFindLimit(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a", "b", "c")
	if got, status := find(t, root, false, 2); len(got) != 2 || !status.Truncated {
		t.Errorf("limit 2: %v %+v", got, status)
	}
	if got, status := find(t, root, false, 3); len(got) != 3 || status.Truncated {
		t.Errorf("limit 3: %v %+v", got, status)
	}
}

func TestFindCountsUnreadableFolders(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs a normal Unix user")
	}
	root := t.TempDir()
	tree(t, root, "locked/x", "open/y")
	locked := filepath.Join(root, "locked")
	os.Chmod(locked, 0)
	defer os.Chmod(locked, 0755)
	got, status := find(t, root, false, 100)
	if status.Unreadable != 1 || !slices.Contains(got, "open/y") {
		t.Errorf("%v %+v", got, status)
	}
}

func TestFindSkipsMacLibraryOnlyFromAbove(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	tree(t, home, "Library/x", "Projects/Library/y")
	got, _ := find(t, home, false, 100)
	if slices.Contains(got, "Library/x") || !slices.Contains(got, "Projects/Library/y") {
		t.Errorf("from home: %v", got)
	}
	if got, _ = find(t, filepath.Join(home, "Library"), false, 100); !slices.Equal(got, []string{"x"}) {
		t.Errorf("from inside Library: %v", got)
	}
}

func TestSkipPaths(t *testing.T) {
	if s := skipPaths("linux", "/home/me"); !s["/proc"] || !s["/sys"] || s["/home/me/Library"] {
		t.Errorf("linux: %v", s)
	}
	if s := skipPaths("darwin", "/Users/me"); !s["/Users/me/Library"] || s["/proc"] {
		t.Errorf("darwin: %v", s)
	}
	if s := skipPaths("darwin", ""); s["Library"] {
		t.Error("skips a relative Library when there's no home folder")
	}
}
