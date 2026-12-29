//go:build unix

package fs

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSizesCountHardLinksOnce(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a/x", "b/other")
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	write(t, filepath.Join(a, "x"), "12345")
	write(t, filepath.Join(b, "other"), "1")
	for _, link := range []string{filepath.Join(a, "again"), filepath.Join(b, "x")} {
		if err := os.Link(filepath.Join(a, "x"), link); err != nil {
			t.Skip("hard links not supported:", err)
		}
	}
	// Each of the given folders has all of it, but only once.
	got := sizes(t, root, a, b)
	if got[root].Bytes != 6 || got[a].Bytes != 5 || got[b].Bytes != 6 {
		t.Errorf("got %+v", got)
	}
}

func TestSizesSkipPipes(t *testing.T) {
	root := t.TempDir()
	pipe := filepath.Join(root, "pipe")
	if err := syscall.Mkfifo(pipe, 0644); err != nil {
		t.Skip("named pipes not supported:", err)
	}
	if got := sizes(t, root, pipe); got[root] != (Size{Done: true}) || got[pipe] != (Size{Done: true}) {
		t.Errorf("got %+v", got)
	}
}

func TestIDOf(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a", "b")
	id := func(name string) fileID {
		info, err := os.Lstat(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		id, links, ok := idOf(info)
		if !ok || links == 0 {
			t.Errorf("%s: %d links, ok %v", name, links, ok)
		}
		return id
	}
	if id("a") != id("a") || id("a") == id("b") || id(".") == id("a") {
		t.Error("wrong identities")
	}
}
