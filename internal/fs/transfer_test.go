package fs

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func runTransfer(t *testing.T, srcs []string, dst string, move bool) TransferStatus {
	t.Helper()
	return wait(t, StartTransfer(srcs, dst, move))
}

func wait(t *testing.T, tr *Transfer) TransferStatus {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if s := tr.Status(); s.Done {
			return s
		}
	}
	t.Fatal("transfer didn't finish")
	return TransferStatus{}
}

// separateDisks makes renames fail as they do between disks.
func separateDisks(t *testing.T) {
	rename = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { rename = os.Rename })
}

// dirs returns two empty folders.
func dirs(t *testing.T) (string, string) {
	return t.TempDir(), t.TempDir()
}

func TestNumbered(t *testing.T) {
	for _, c := range []struct {
		name  string
		isDir bool
		want  string
	}{
		{"a.txt", false, "a 2.txt"}, {"a", false, "a 2"}, {".env", false, ".env 2"}, {"v1.2", true, "v1.2 2"},
	} {
		if got := numbered(c.name, 2, c.isDir); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCopyKeepsContentsAndDetails(t *testing.T) {
	src, dst := dirs(t)
	tree(t, src, "d/inner/x")
	d := filepath.Join(src, "d")
	write(t, filepath.Join(d, "run.sh"), "script")
	os.Chmod(filepath.Join(d, "run.sh"), 0755)
	if err := os.Symlink("run.sh", filepath.Join(d, "link")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(filepath.Join(d, "run.sh"), old, old)
	os.Chmod(filepath.Join(d, "inner"), 0555) // read-only folder
	os.Chtimes(d, old, old)
	t.Cleanup(func() {
		os.Chmod(filepath.Join(d, "inner"), 0755)
		os.Chmod(filepath.Join(dst, "d", "inner"), 0755)
	})

	s := runTransfer(t, []string{d}, dst, false)
	if s.Results[0].Err != nil {
		t.Fatal(s.Results[0].Err)
	}
	out := filepath.Join(dst, "d")
	if read(t, filepath.Join(out, "run.sh")) != "script" || !exists(filepath.Join(out, "inner", "x")) {
		t.Error("contents missing")
	}
	if target, _ := os.Readlink(filepath.Join(out, "link")); target != "run.sh" {
		t.Errorf("link points to %q", target)
	}
	for _, name := range []string{"d", "d/run.sh"} {
		if info, _ := os.Stat(filepath.Join(dst, name)); !info.ModTime().Equal(old) {
			t.Errorf("%s: date is %v", name, info.ModTime())
		}
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(filepath.Join(out, "run.sh")); info.Mode().Perm() != 0755 {
			t.Errorf("file permissions %v", info.Mode())
		}
		if info, _ := os.Stat(filepath.Join(out, "inner")); info.Mode().Perm() != 0555 {
			t.Errorf("folder permissions %v", info.Mode())
		}
	}
	if !exists(filepath.Join(d, "run.sh")) || s.Bytes != int64(len("script")) {
		t.Errorf("original missing, or wrong byte count %d", s.Bytes)
	}
}

func TestTransferNeverOverwrites(t *testing.T) {
	for name, setup := range map[string]func(*testing.T) bool{
		"copy":               func(*testing.T) bool { return false },
		"move":               func(*testing.T) bool { return true },
		"move between disks": func(t *testing.T) bool { separateDisks(t); return true },
	} {
		t.Run(name, func(t *testing.T) {
			move := setup(t)
			src, dst := dirs(t)
			write(t, filepath.Join(src, "a.txt"), "new")
			write(t, filepath.Join(dst, "a.txt"), "old")
			write(t, filepath.Join(dst, "a 2.txt"), "old 2")
			tree(t, src, "folder/new")
			os.Mkdir(filepath.Join(dst, "folder"), 0755) // a rename could replace it

			s := runTransfer(t, []string{filepath.Join(src, "a.txt"), filepath.Join(src, "folder")}, dst, move)
			for _, r := range s.Results {
				if r.Err != nil {
					t.Error(r.Err)
				}
			}
			if got := names(t, dst); !slices.Equal(got, []string{"a 2.txt", "a 3.txt", "a.txt", "folder", "folder 2"}) {
				t.Errorf("got %v", got)
			}
			if read(t, filepath.Join(dst, "a.txt")) != "old" || read(t, filepath.Join(dst, "a 3.txt")) != "new" {
				t.Error("wrong contents")
			}
			if left := len(names(t, src)); move && left != 0 || !move && left != 2 {
				t.Errorf("%d originals left", left)
			}
		})
	}
}

func TestCopyInSameFolderMakesDuplicate(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.txt"), "x")
	runTransfer(t, []string{filepath.Join(dir, "a.txt")}, dir, false)
	if got := names(t, dir); !slices.Equal(got, []string{"a 2.txt", "a.txt"}) {
		t.Errorf("got %v", got)
	}
	if s := runTransfer(t, []string{filepath.Join(dir, "a.txt")}, dir, true); s.Results[0].Err == nil {
		t.Error("moving to the same folder should be refused")
	}
}

func TestFolderCannotGoInsideItself(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "d/sub/x")
	d, link := filepath.Join(root, "d"), filepath.Join(root, "link")
	targets := []string{d, filepath.Join(d, "sub")}
	if os.Symlink(filepath.Join(d, "sub"), link) == nil {
		targets = append(targets, link)
	}
	if !caseSensitive(t) {
		targets = append(targets, filepath.Join(root, "D", "SUB"))
	}
	for _, target := range targets {
		for _, move := range []bool{false, true} {
			if s := runTransfer(t, []string{d}, target, move); s.Results[0].Err == nil {
				t.Errorf("into %s (move %v): expected an error", target, move)
			}
		}
	}
	if got := names(t, filepath.Join(d, "sub")); !slices.Equal(got, []string{"x"}) {
		t.Errorf("sub now holds %v", got)
	}
}

func TestFailedItemLeavesNothingBehindAndOthersContinue(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs a normal Unix user")
	}
	separateDisks(t)
	src, dst := dirs(t)
	tree(t, src, "bad/a", "bad/locked", "good")
	os.Chmod(filepath.Join(src, "bad", "locked"), 0)

	s := runTransfer(t, []string{filepath.Join(src, "bad"), filepath.Join(src, "good")}, dst, true)
	if s.Results[0].Err == nil || s.Results[0].Dst != "" || s.Results[1].Err != nil {
		t.Errorf("results: %+v", s.Results)
	}
	if got := names(t, dst); !slices.Equal(got, []string{"good"}) {
		t.Errorf("destination holds %v", got)
	}
	if got := names(t, filepath.Join(src, "bad")); len(got) != 2 {
		t.Errorf("originals left: %v", got)
	}
}

func TestMoveBetweenDisksKeepsWhatItDidNotCopy(t *testing.T) {
	src, dst := dirs(t)
	tree(t, src, "d/same", "d/changed")
	d := filepath.Join(src, "d")
	info, _ := os.Lstat(d)
	c := copier{t: &Transfer{}}
	if _, err := c.copyInto(transferItem{src: d, dir: dst, name: "d"}, info); err != nil {
		t.Fatal(err)
	}
	// Both of these happen after copying, but before the originals are removed.
	write(t, filepath.Join(d, "changed"), "edited")
	write(t, filepath.Join(d, "added"), "new")

	if c.removeOriginals() == nil {
		t.Error("expected an error")
	}
	if got := names(t, d); !slices.Equal(got, []string{"added", "changed"}) {
		t.Errorf("left %v", got)
	}
}

func TestCancelRemovesIncompleteCopy(t *testing.T) {
	src, dst := dirs(t)
	tree(t, src, "d/a")
	d := filepath.Join(src, "d")
	big := filepath.Join(d, "big")
	write(t, big, "")
	if err := os.Truncate(big, 64<<30); err != nil { // sparse, so takes no space
		t.Skip("large sparse files not supported:", err)
	}
	tr := StartTransfer([]string{d, filepath.Join(src, "never")}, dst, false)
	for tr.Status().Bytes == 0 && !tr.Status().Done {
		time.Sleep(time.Millisecond)
	}
	tr.Cancel()
	s := wait(t, tr)
	if !s.Cancelled || len(s.Results) != 0 {
		t.Errorf("cancelled %v, results %+v", s.Cancelled, s.Results)
	}
	if got := names(t, dst); len(got) != 0 {
		t.Errorf("left behind %v", got)
	}
	if !exists(big) {
		t.Error("original is gone")
	}
}

func TestMissingSource(t *testing.T) {
	dir := t.TempDir()
	s := runTransfer(t, []string{filepath.Join(dir, "missing")}, dir, false)
	if !errors.Is(s.Results[0].Err, os.ErrNotExist) || strings.Contains(s.Results[0].Dst, "missing") {
		t.Errorf("%+v", s.Results[0])
	}
}

// setFree makes the disk seem to have this much free space.
func setFree(t *testing.T, free func() (int64, bool)) {
	freeSpace = func(string) (int64, bool) { return free() }
	t.Cleanup(func() { freeSpace = diskFree })
}

// writeFull writes a file that takes up as much space as it's long.
func writeFull(t *testing.T, path string, size int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	random := make([]byte, size) // so that the disk can't compress it
	rand.Read(random)
	if _, err := f.Write(random); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil { // or the space may not be known yet
		t.Fatal(err)
	}
	if info, _ := f.Stat(); leastSpace(info) != int64(size) {
		t.Skip("this disk doesn't say how much space files take")
	}
}

func TestTotal(t *testing.T) {
	for name, setup := range map[string]func(*testing.T) bool{
		"copy":               func(*testing.T) bool { return false },
		"move between disks": func(t *testing.T) bool { separateDisks(t); return true },
	} {
		t.Run(name, func(t *testing.T) {
			move := setup(t)
			src, dst := dirs(t)
			tree(t, src, "d/inner/x", "d/y", "e/z", "f")
			var srcs []string
			for _, name := range []string{"d/inner/x", "d/y", "e/z", "f"} {
				write(t, filepath.Join(src, name), strings.Repeat("x", 1000))
			}
			for _, name := range names(t, src) {
				srcs = append(srcs, filepath.Join(src, name))
			}
			tr := StartTransfer(srcs, dst, move)
			for {
				s := tr.Status()
				if s.TotalFinal && s.Total != 4000 || s.Total > 4000 || s.Bytes > s.Total {
					t.Fatalf("%d of %d, final %v", s.Bytes, s.Total, s.TotalFinal)
				}
				if s.Done {
					if s.Bytes != 4000 || !s.TotalFinal || len(s.Results) != 3 {
						t.Errorf("ended with %+v", s)
					}
					break
				}
			}
		})
	}
}

func TestMoveWithinDiskIsNotCounted(t *testing.T) {
	setFree(t, func() (int64, bool) { t.Error("free space doesn't matter"); return 0, true })
	src, dst := dirs(t)
	write(t, filepath.Join(src, "a"), "123")
	s := runTransfer(t, []string{filepath.Join(src, "a")}, dst, true)
	if s.Results[0].Err != nil || s.Bytes != 0 || s.Total != 0 || !s.TotalFinal {
		t.Errorf("got %+v", s)
	}
}

func TestMoveRenamesFirst(t *testing.T) {
	src, dst := dirs(t)
	write(t, filepath.Join(src, "far"), "123")
	write(t, filepath.Join(src, "near"), "12345")
	rename = func(from, to string) error {
		if filepath.Base(from) == "far" {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })

	s := runTransfer(t, []string{filepath.Join(src, "far"), filepath.Join(src, "near")}, dst, true)
	if len(s.Results) != 2 || filepath.Base(s.Results[0].Src) != "near" || s.Bytes != 3 || s.Total != 3 {
		t.Errorf("got %+v", s)
	}
	for _, r := range s.Results {
		if r.Err != nil || !r.Moved.OK() || !exists(r.Dst) || exists(r.Src) {
			t.Errorf("%+v", r)
		}
	}
}

func TestTotalWhenFilesChange(t *testing.T) {
	for _, size := range []int{0, 10, 5000} {
		src, dst := dirs(t)
		a, b := filepath.Join(src, "a"), filepath.Join(src, "b")
		write(t, a, strings.Repeat("x", 1000))
		write(t, b, "12345")
		calls := 0
		setFree(t, func() (int64, bool) {
			if calls++; calls == 2 { // after a was counted, and before it's copied
				write(t, a, strings.Repeat("x", size))
			}
			return 1 << 40, true
		})
		s := runTransfer(t, []string{a, b}, dst, false)
		if want := int64(size) + 5; s.Bytes != want || s.Total != want || !s.TotalFinal {
			t.Errorf("size %d: %d of %d, final %v", size, s.Bytes, s.Total, s.TotalFinal)
		}
	}
}

func TestTotalLeavesOutWhatFailed(t *testing.T) {
	src := t.TempDir()
	tree(t, src, "d/sub/x", "ok")
	write(t, filepath.Join(src, "d", "sub", "x"), "too much")
	write(t, filepath.Join(src, "ok"), "123")
	// A folder can't go inside itself.
	s := runTransfer(t, []string{filepath.Join(src, "d"), filepath.Join(src, "missing"), filepath.Join(src, "ok")},
		filepath.Join(src, "d", "sub"), false)
	if s.Results[0].Err == nil || s.Results[1].Err == nil || s.Results[2].Err != nil {
		t.Errorf("results %+v", s.Results)
	}
	if s.Bytes != 3 || s.Total != 3 || !s.TotalFinal {
		t.Errorf("%d of %d, final %v", s.Bytes, s.Total, s.TotalFinal)
	}
}

func TestNotEnoughSpace(t *testing.T) {
	for name, setup := range map[string]func(*testing.T) bool{
		"copy":               func(*testing.T) bool { return false },
		"move between disks": func(t *testing.T) bool { separateDisks(t); return true },
	} {
		t.Run(name, func(t *testing.T) {
			move := setup(t)
			setFree(t, func() (int64, bool) { return 100 << 10, true })
			src, dst := dirs(t)
			tree(t, src, "d/a", "small")
			d, small := filepath.Join(src, "d"), filepath.Join(src, "small")
			writeFull(t, filepath.Join(d, "a"), 64<<10)
			writeFull(t, filepath.Join(d, "b"), 64<<10)
			writeFull(t, small, 64<<10)

			s := runTransfer(t, []string{d, small}, dst, move)
			if err := s.Results[0].Err; err == nil || err.Error() != "not enough space: needs 128.0 KB, 100.0 KB free" {
				t.Errorf("got %v", err)
			}
			if s.Results[0].Dst != "" || s.Results[1].Err != nil {
				t.Errorf("results %+v", s.Results)
			}
			if got := names(t, dst); !slices.Equal(got, []string{"small"}) || len(names(t, d)) != 2 {
				t.Errorf("destination holds %v, original %v", got, names(t, d))
			}
			if s.Bytes != 64<<10 || s.Total != s.Bytes || !s.TotalFinal {
				t.Errorf("%d of %d, final %v", s.Bytes, s.Total, s.TotalFinal)
			}
		})
	}
}

func TestUndoWithoutSpace(t *testing.T) {
	src, dst := dirs(t)
	a := filepath.Join(src, "a")
	writeFull(t, a, 64<<10)
	moved := runTransfer(t, []string{a}, dst, true).Results[0].Moved
	separateDisks(t)
	setFree(t, func() (int64, bool) { return 1000, true })
	if s := wait(t, StartRestore([]Moved{moved})); s.Results[0].Err == nil || exists(a) || !moved.Matches() {
		t.Errorf("got %+v", s.Results[0])
	}
	setFree(t, func() (int64, bool) { return 64 << 10, true }) // exactly enough
	if s := wait(t, StartRestore([]Moved{moved})); s.Results[0].Err != nil || !exists(a) || s.Total != 64<<10 {
		t.Errorf("got %+v", s)
	}
}

func TestUnknownFreeSpaceIsTried(t *testing.T) {
	setFree(t, func() (int64, bool) { return 0, false })
	src, dst := dirs(t)
	writeFull(t, filepath.Join(src, "a"), 64<<10)
	if s := runTransfer(t, []string{filepath.Join(src, "a")}, dst, false); s.Results[0].Err != nil {
		t.Error(s.Results[0].Err)
	}
}

func TestSparseFileNeedsLittleSpace(t *testing.T) {
	setFree(t, func() (int64, bool) { return 1 << 20, true })
	src, dst := dirs(t)
	sparse := filepath.Join(src, "sparse")
	write(t, sparse, "")
	if err := os.Truncate(sparse, 8<<20); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(sparse); leastSpace(info) > 1<<20 {
		t.Skip("sparse files not supported")
	}
	if s := runTransfer(t, []string{sparse}, dst, false); s.Results[0].Err != nil || s.Total != 8<<20 {
		t.Errorf("got %+v", s)
	}
}

func TestCancelWhileCounting(t *testing.T) {
	setFree(t, func() (int64, bool) { return 1 << 40, true })

	// A disk that doesn't answer is never done counting.
	stuck := &Transfer{}
	result := make(chan error, 1)
	go func() { result <- stuck.checkSpace(&copyJob{counted: make(chan struct{})}) }()
	stuck.Cancel()
	select {
	case err := <-result:
		if !errors.Is(err, errCancelled) {
			t.Errorf("got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("kept waiting")
	}

	src, dst := dirs(t)
	tree(t, src, "d/a", "d/b")
	started := make(chan *Transfer, 1)
	setFree(t, func() (int64, bool) {
		tr := <-started
		tr.Cancel()
		return 1 << 40, true
	})
	tr := StartTransfer([]string{filepath.Join(src, "d")}, dst, false)
	started <- tr
	if s := wait(t, tr); !s.Cancelled || len(s.Results) != 0 || len(names(t, dst)) != 0 {
		t.Errorf("got %+v, destination holds %v", s, names(t, dst))
	}
}
