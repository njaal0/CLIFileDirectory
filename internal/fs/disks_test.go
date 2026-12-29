package fs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestRealDisks needs NAVCD_TEST_DISK to be a folder on another filesystem
// than the temporary folder. CI sets it. Otherwise this is only simulated.
func TestRealDisks(t *testing.T) {
	disk := os.Getenv("NAVCD_TEST_DISK")
	if disk == "" {
		t.Skip("NAVCD_TEST_DISK isn't set")
	}
	other, err := os.MkdirTemp(disk, "navcd")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(other)
	src := t.TempDir()
	tree(t, src, "d/inner/x")
	d := filepath.Join(src, "d")
	if err := os.Rename(d, filepath.Join(other, "probe")); err == nil {
		t.Fatal("NAVCD_TEST_DISK is on the same filesystem as the temporary folder")
	}

	r := runTransfer(t, []string{d}, other, true).Results[0]
	if r.Err != nil || exists(d) || !exists(filepath.Join(other, "d", "inner", "x")) {
		t.Fatalf("move: %v", r.Err)
	}
	trash, _, infos := xdgTrash(t)
	if _, err := trashXDG(r.Dst, trash); err == nil || !strings.Contains(err.Error(), "another disk") {
		t.Errorf("trash: %v", err)
	}
	if !exists(r.Dst) || len(names(t, infos)) != 0 {
		t.Error("trashing from another disk didn't fail cleanly")
	}
	if u := restore(t, r.Moved)[0]; u.Err != nil || exists(r.Dst) || !exists(filepath.Join(d, "inner", "x")) {
		t.Errorf("undo: %v", u.Err)
	}
}

// TestRealDisksTrash deletes from the disk in NAVCD_TEST_DISK, which gets a
// trash at its top. Only what this test puts there is removed again.
func TestRealDisksTrash(t *testing.T) {
	disk := os.Getenv("NAVCD_TEST_DISK")
	if disk == "" || runtime.GOOS != "linux" {
		t.Skip("NAVCD_TEST_DISK isn't set, or this isn't Linux")
	}
	home := trashDir(t)
	other, err := os.MkdirTemp(disk, "navcd")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(other)
	tree(t, other, "real/d/inner/x")
	for link, target := range map[string]string{"folder": "real", "real/link": t.TempDir()} {
		if err := os.Symlink(target, filepath.Join(other, link)); err != nil {
			t.Fatal(err)
		}
	}

	// The folder is reached through a symlink. The link in it points to the
	// disk with the home trash, but is itself on this one.
	for _, name := range []string{"d", "link"} {
		path := filepath.Join(other, "folder", name)
		m, err := MoveToTrash(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		trash := filepath.Dir(filepath.Dir(m.To))
		top := filepath.Dir(trash)
		if filepath.Base(trash) == strconv.Itoa(os.Getuid()) { // in a shared .Trash
			top = filepath.Dir(top)
		}
		t.Log("trash:", trash)
		if m.From != path || exists(path) || len(names(t, home)) != 0 {
			t.Errorf("%s: %+v", name, m)
		}
		origin := infoPath(t, m.trashInfo)
		if real, _ := filepath.EvalSymlinks(filepath.Dir(path)); filepath.Join(top, origin) != filepath.Join(real, name) || filepath.IsAbs(origin) {
			t.Errorf("%s: info says %q", name, origin)
		}
		if r := restore(t, m)[0]; r.Err != nil || !exists(path) || exists(m.trashInfo) {
			t.Errorf("%s: undo: %v", name, r.Err)
		}
		// These fail if there's anything else in them.
		for _, dir := range []string{"info", "files", ""} {
			os.Remove(filepath.Join(trash, dir))
		}
	}
	if got := names(t, filepath.Join(other, "real")); !slices.Equal(got, []string{"d", "link"}) {
		t.Errorf("got %q after undo", got)
	}
}
