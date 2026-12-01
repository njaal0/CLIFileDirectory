package fs

import (
	"os"
	"path/filepath"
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
