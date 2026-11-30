package fs

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func restore(t *testing.T, moves ...Moved) []TransferResult {
	t.Helper()
	for _, m := range moves {
		if !m.OK() {
			t.Fatalf("nothing to restore: %+v", m)
		}
	}
	return wait(t, StartRestore(moves)).Results
}

func TestRestoreFromTrash(t *testing.T) {
	trash := trashDir(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	var moves []Moved
	for _, content := range []string{"first", "second"} {
		write(t, path, content)
		m, err := MoveToTrash(path)
		if err != nil {
			t.Fatal(err)
		}
		moves = append(moves, m)
	}

	// Both were called a.txt. Each has to be found again, and the second one
	// can't go back while the first is there.
	r := restore(t, moves[0])
	if r[0].Err != nil || read(t, path) != "first" {
		t.Fatalf("%v", r[0].Err)
	}
	if r = restore(t, moves[1]); r[0].Err == nil || r[0].Dst != "" {
		t.Error("restored on top of another file")
	}
	if read(t, path) != "first" || len(names(t, trash)) != 1 {
		t.Error("something was lost")
	}
	os.Remove(path)
	if r = restore(t, moves[1]); r[0].Err != nil || read(t, path) != "second" {
		t.Errorf("second attempt: %v", r[0].Err)
	}
	if runtime.GOOS != "darwin" {
		if left := names(t, filepath.Join(filepath.Dir(trash), "info")); len(left) != 0 {
			t.Errorf("info files left: %v", left)
		}
	}
}

func TestRestoreWithoutListingTrash(t *testing.T) {
	// This is what macOS does to programs without full disk access.
	if os.Getuid() <= 0 {
		t.Skip("needs a normal Unix user")
	}
	trash := trashDir(t)
	os.MkdirAll(trash, 0700)
	os.Chmod(trash, 0300)
	defer os.Chmod(trash, 0700)
	if _, err := os.ReadDir(trash); err == nil {
		t.Fatal("the test folder can be listed")
	}
	path := filepath.Join(t.TempDir(), "a")
	write(t, path, "x")
	m, err := MoveToTrash(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := restore(t, m); r[0].Err != nil || read(t, path) != "x" {
		t.Errorf("%v", r[0].Err)
	}
}

func TestTrashStopsIfNamesCannotBeChecked(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs a normal Unix user")
	}
	trash := trashDir(t)
	os.MkdirAll(trash, 0700)
	os.Chmod(trash, 0600) // can be listed, but not looked into
	defer os.Chmod(trash, 0700)
	path := filepath.Join(t.TempDir(), "a")
	write(t, path, "x")
	if _, err := MoveToTrash(path); err == nil || !strings.Contains(err.Error(), "cannot check") {
		t.Errorf("err = %v", err)
	}
	if !exists(path) {
		t.Error("the file is gone")
	}
}

func TestRestoreLeavesReplacementsAlone(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "from"), filepath.Join(dir, "to")
	write(t, to, "moved")
	m := RecordMove(from, to)

	write(t, to, "edited") // still the same file
	if r := restore(t, m); r[0].Err != nil || read(t, from) != "edited" {
		t.Fatalf("an edited file wasn't restored: %v", r[0].Err)
	}

	m = RecordMove(to, from)
	other := filepath.Join(dir, "other")
	write(t, other, "unrelated")
	os.Rename(other, from)
	if r := restore(t, m); r[0].Err == nil || read(t, from) != "unrelated" || exists(to) {
		t.Error("moved something else instead")
	}
}

func TestRestoreNeedsOriginalFolder(t *testing.T) {
	src, dst := dirs(t)
	gone := filepath.Join(src, "gone")
	write(t, filepath.Join(dst, "a"), "x")
	m := RecordMove(filepath.Join(gone, "a"), filepath.Join(dst, "a"))
	if r := restore(t, m); r[0].Err == nil || !exists(m.To) || exists(gone) {
		t.Errorf("err = %v", r[0].Err)
	}
}

func TestRestoreRenames(t *testing.T) {
	for _, pair := range [][2]string{{"old", "new"}, {"readme", "README"}} {
		dir := t.TempDir()
		from, to := filepath.Join(dir, pair[0]), filepath.Join(dir, pair[1])
		write(t, from, "x")
		if err := RenameEntry(from, to); err != nil {
			t.Fatal(err)
		}
		if r := restore(t, RecordMove(from, to)); r[0].Err != nil {
			t.Error(r[0].Err)
		}
		if got := names(t, dir); !slices.Equal(got, pair[:1]) {
			t.Errorf("got %v, want %v", got, pair[:1])
		}
	}
}

func TestRestoreMoves(t *testing.T) {
	for _, separate := range []bool{false, true} {
		src, dst := dirs(t)
		tree(t, src, "d/x", "a")
		write(t, filepath.Join(dst, "a"), "was here") // so ours becomes "a 2"
		if separate {
			separateDisks(t)
		}
		var moves []Moved
		for _, r := range runTransfer(t, []string{filepath.Join(src, "d"), filepath.Join(src, "a")}, dst, true).Results {
			moves = append(moves, r.Moved)
		}
		for _, r := range restore(t, moves...) {
			if r.Err != nil {
				t.Error(r.Err)
			}
		}
		if got := names(t, src); !slices.Equal(got, []string{"a", "d"}) || !exists(filepath.Join(src, "d", "x")) {
			t.Errorf("separate disks %v: restored %v", separate, got)
		}
		if got := names(t, dst); !slices.Equal(got, []string{"a"}) || read(t, filepath.Join(dst, "a")) != "was here" {
			t.Errorf("separate disks %v: left %v", separate, got)
		}

		// Restoring between disks can't overwrite anything either.
		write(t, filepath.Join(dst, "b"), "moved")
		write(t, filepath.Join(src, "b"), "in the way")
		m := RecordMove(filepath.Join(src, "b"), filepath.Join(dst, "b"))
		if r := restore(t, m); r[0].Err == nil || read(t, m.From) != "in the way" || read(t, m.To) != "moved" {
			t.Errorf("separate disks %v: overwrote a file", separate)
		}
	}
}

func TestCopiesCannotBeRestored(t *testing.T) {
	src, dst := dirs(t)
	write(t, filepath.Join(src, "a"), "x")
	if s := runTransfer(t, []string{filepath.Join(src, "a")}, dst, false); s.Results[0].Moved.OK() {
		t.Error("a copy was recorded as a move")
	}
}
