package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sizes waits for the sizes of paths.
func sizes(t *testing.T, paths ...string) map[string]Size {
	t.Helper()
	return waitSizes(t, StartSizes(paths)).Sizes
}

func waitSizes(t *testing.T, s *Sizer) SizeStatus {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if status := s.Status(); status.Done {
			return status
		}
	}
	t.Fatal("sizes didn't finish")
	return SizeStatus{}
}

func TestSizes(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a/deep/er/x", "a/.hidden/y", "b/z", "empty/sub/none")
	write(t, filepath.Join(root, "a/deep/er/x"), "12345")
	write(t, filepath.Join(root, "a/.hidden/y"), "123")
	write(t, filepath.Join(root, "b/z"), "12")
	a, b, empty := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "empty")
	file, missing := filepath.Join(b, "z"), filepath.Join(root, "missing")

	got := sizes(t, root, a, b, empty, file, missing, a)
	for path, want := range map[string]Size{
		root:    {Bytes: 10, Done: true},
		a:       {Bytes: 8, Done: true},
		b:       {Bytes: 2, Done: true},
		empty:   {Done: true},
		file:    {Bytes: 2, Done: true},
		missing: {Done: true, Partial: true},
	} {
		if got[path] != want {
			t.Errorf("%s: got %+v, want %+v", filepath.Base(path), got[path], want)
		}
	}
	if len(got) != 6 {
		t.Errorf("got %d sizes: %v", len(got), got)
	}
	if got := sizes(t); len(got) != 0 {
		t.Errorf("no paths gave %v", got)
	}
}

func TestSizesDoNotFollowSymlinks(t *testing.T) {
	root, outside := dirs(t)
	tree(t, root, "d/x")
	write(t, filepath.Join(outside, "big"), strings.Repeat("x", 100_000))
	d := filepath.Join(root, "d")
	links := []string{filepath.Join(d, "loop"), filepath.Join(d, "out"), filepath.Join(d, "file")}
	var want int64
	for i, target := range []string{root, outside, filepath.Join(outside, "big")} {
		if err := os.Symlink(target, links[i]); err != nil {
			t.Skip("symlinks not supported:", err)
		}
		info, err := os.Lstat(links[i])
		if err != nil {
			t.Fatal(err)
		}
		want += info.Size()
	}
	got := sizes(t, d, links[1])
	if got[d] != (Size{Bytes: want, Done: true}) {
		t.Errorf("got %+v, want %d bytes", got[d], want)
	}
	if s := got[links[1]]; !s.Done || s.Bytes > 1000 {
		t.Errorf("a link itself: %+v", s)
	}
}

func TestSizesWithUnreadableFolder(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs a normal Unix user")
	}
	root := t.TempDir()
	tree(t, root, "d/locked/x", "d/open/y", "ok/z")
	d, ok := filepath.Join(root, "d"), filepath.Join(root, "ok")
	write(t, filepath.Join(d, "open", "y"), "123")
	locked := filepath.Join(d, "locked")
	os.Chmod(locked, 0)
	defer os.Chmod(locked, 0755)

	got := sizes(t, d, ok, locked)
	if got[d] != (Size{Bytes: 3, Done: true, Partial: true}) || got[ok] != (Size{Done: true}) ||
		got[locked] != (Size{Done: true, Partial: true}) {
		t.Errorf("got %+v", got)
	}
}

func TestSizesWhileCounting(t *testing.T) {
	root := t.TempDir()
	const files = 2*readBatch + 10 // more than are read at a time
	for i := range files {
		write(t, filepath.Join(root, fmt.Sprint(i)), "12")
	}
	s := StartSizes([]string{root})
	var last Size
	for {
		status := s.Status()
		size := status.Sizes[root]
		if size.Bytes < last.Bytes || last.Done && size != last {
			t.Fatalf("went from %+v to %+v", last, size)
		}
		last = size
		status.Sizes[root] = Size{Bytes: -1} // it's a copy, so this does nothing
		if status.Done {
			break
		}
	}
	if last != (Size{Bytes: 2 * files, Done: true}) {
		t.Errorf("got %+v", last)
	}
}

func TestStopSizes(t *testing.T) {
	root := t.TempDir()
	var paths []string
	for i := range 50 {
		tree(t, root, fmt.Sprintf("%d/a/b/c", i))
		paths = append(paths, filepath.Join(root, fmt.Sprint(i)))
	}
	s := StartSizes(paths)
	s.Stop()
	s.Stop() // does no harm
	waitSizes(t, s)

	size := &Size{}
	if s.count(root, size); size.Done {
		t.Error("done despite being stopped")
	}
}

func TestReadTreeStops(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a", "b", "c", "d/e", "d/f")
	visited := 0
	readTree(root, func(string, os.FileInfo) bool { visited++; return true }, func() bool { return visited == 2 })
	if visited != 2 {
		t.Errorf("visited %d after being stopped at 2", visited)
	}
}

func TestNotReal(t *testing.T) {
	for _, c := range []struct {
		goos, path string
		want       bool
	}{
		{"linux", "/proc", true}, {"linux", "/proc/", true}, {"linux", "/sys/kernel", true},
		{"linux", "/", false}, {"linux", "/process", false}, {"linux", "/home/me/proc", false}, {"linux", "proc", false},
		{"darwin", "/proc", false},
	} {
		if filepath.Separator != '/' {
			t.Skip("needs Unix paths")
		}
		if got := notReal(c.goos, c.path); got != c.want {
			t.Errorf("%s on %s: got %v", c.path, c.goos, got)
		}
	}
}

func TestSizesLeaveOutLibrary(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	library := filepath.Join(home, "Library")
	t.Setenv("HOME", home)
	if !LeftOut(library) {
		t.Skip("only on macOS")
	}
	tree(t, home, "Library/x", "docs/Library/y")
	write(t, filepath.Join(library, "x"), "12345")
	write(t, filepath.Join(home, "docs/Library/y"), "123")
	got := sizes(t, root, library)
	if got[root] != (Size{Bytes: 3, Done: true, Partial: true}) || got[library] != (Size{Bytes: 5, Done: true}) {
		t.Errorf("got %+v", got)
	}
	if LeftOut(home) || LeftOut(filepath.Join(home, "docs", "Library")) {
		t.Error("left out too much")
	}
}
