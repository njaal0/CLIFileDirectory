package fs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

var errCancelled = errors.New("cancelled")

// rename is replaced in tests to simulate moving between disks.
var rename = os.Rename

// TransferResult is the outcome for one of the items being copied or moved.
type TransferResult struct {
	Src string
	Dst string // where it ended up, or "" if it didn't get there
	// Err can be set together with Dst: the item arrived, but its original
	// couldn't be completely removed.
	Err error
	// Moved can undo a move. It isn't set for copies, or if part of the
	// original is still there.
	Moved Moved
}

// transferItem is something to be copied or moved into dir.
type transferItem struct {
	src, dir, name string
	// restore is set when putting something back. Then it has to get exactly
	// this name, rather than a numbered one if the name is taken.
	restore *Moved
}

// dst returns where to put the item on the nth attempt.
func (it transferItem) dst(n int, isDir bool) (string, error) {
	if n > 1 && it.restore != nil {
		return "", fmt.Errorf("%q already exists", it.name)
	}
	return filepath.Join(it.dir, numbered(it.name, n, isDir)), nil
}

// TransferStatus describes how far a transfer has come.
type TransferStatus struct {
	Done      bool
	Cancelled bool             // stopped before every item was handled
	Current   string           // name of the item being handled
	Results   []TransferResult // one for each item handled so far
	Bytes     int64            // copied so far; stays 0 for moves within a disk
}

// Transfer copies or moves items into a folder in the background.
//
// It never overwrites anything: if a name is taken, the new item gets a
// number. Each item arrives completely or not at all.
type Transfer struct {
	cancelled atomic.Bool
	bytes     atomic.Int64

	mu     sync.Mutex
	status TransferStatus
}

// StartTransfer starts copying (or moving) srcs into dstDir.
func StartTransfer(srcs []string, dstDir string, move bool) *Transfer {
	items := make([]transferItem, len(srcs))
	for i, src := range srcs {
		items[i] = transferItem{src: src, dir: dstDir, name: filepath.Base(src)}
	}
	t := &Transfer{}
	go t.run(items, move)
	return t
}

// Cancel stops the transfer and removes the incomplete item. Items that are
// already done stay where they are.
func (t *Transfer) Cancel() { t.cancelled.Store(true) }

func (t *Transfer) Status() TransferStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.status
	s.Results = append([]TransferResult(nil), s.Results...)
	s.Bytes = t.bytes.Load()
	return s
}

func (t *Transfer) run(items []transferItem, move bool) {
	cancelled := false
	for _, it := range items {
		if t.cancelled.Load() {
			cancelled = true
			break
		}
		t.mu.Lock()
		t.status.Current = it.name
		t.mu.Unlock()

		dst, err := t.transfer(it, move)
		if errors.Is(err, errCancelled) {
			cancelled = true
			break
		}
		result := TransferResult{Src: it.src, Dst: dst, Err: err}
		if move && err == nil {
			result.Moved = RecordMove(it.src, dst)
			if it.restore != nil && it.restore.trashInfo != "" {
				_ = os.Remove(it.restore.trashInfo) // it's no longer in the Trash
			}
		}
		t.mu.Lock()
		t.status.Results = append(t.status.Results, result)
		t.mu.Unlock()
	}
	t.mu.Lock()
	t.status.Done, t.status.Cancelled = true, cancelled
	t.mu.Unlock()
}

func (t *Transfer) transfer(it transferItem, move bool) (string, error) {
	info, err := os.Lstat(it.src)
	if err != nil {
		return "", err
	}
	if it.restore != nil {
		if err := it.restore.checkRestore(info); err != nil {
			return "", err
		}
	}
	if info.IsDir() {
		inside, err := isInside(info, it.dir)
		if err != nil {
			return "", err
		}
		if inside {
			return "", errors.New("can't put a folder inside itself")
		}
	}
	if move {
		if it.restore == nil {
			same, err := sameDir(filepath.Dir(it.src), it.dir)
			if err != nil {
				return "", err
			}
			if same {
				return "", errors.New("already in this folder")
			}
		}
		dst, err := moveByRename(it, info)
		if !errors.Is(err, syscall.EXDEV) {
			return dst, err
		}
		// Different disks: copy instead, then remove the original.
	}

	c := copier{t: t}
	dst, err := c.copyInto(it, info)
	if err != nil {
		return "", err
	}
	if move {
		return dst, c.removeOriginals()
	}
	return dst, nil
}

func moveByRename(it transferItem, info os.FileInfo) (string, error) {
	for n := 1; ; n++ {
		dst, err := it.dst(n, info.IsDir())
		if err != nil {
			return "", err
		}
		// Undoing a rename can be a change of case only, which nameTaken
		// handles. Other moves are always to another folder.
		var taken bool
		if it.restore != nil {
			taken, err = nameTaken(it.src, dst)
		} else {
			var free bool
			free, err = isFree(dst)
			taken = !free
		}
		if err != nil {
			return "", err
		}
		if taken {
			continue
		}
		if err := rename(it.src, dst); err != nil {
			return "", err
		}
		return dst, nil
	}
}

// numbered returns name for n = 1, and then "name 2.txt", "name 3.txt", …
func numbered(name string, n int, isDir bool) string {
	if n == 1 {
		return name
	}
	ext := filepath.Ext(name)
	if isDir || ext == name { // folders and names like ".env" have no extension
		ext = ""
	}
	return fmt.Sprintf("%s %d%s", strings.TrimSuffix(name, ext), n, ext)
}

func sameDir(a, b string) (bool, error) {
	ai, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(ai, bi), nil
}

// isInside reports whether dir is the given folder or somewhere below it. It
// compares the folders themselves, since one can have several spellings.
func isInside(folder os.FileInfo, dir string) (bool, error) {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false, err
	}
	for {
		info, err := os.Stat(dir)
		if err != nil {
			return false, err
		}
		if os.SameFile(folder, info) {
			return true, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false, nil
		}
		dir = parent
	}
}

// copier copies one item, and keeps track of what it copied.
type copier struct {
	t      *Transfer
	copied []copiedEntry // folders come before their contents
}

type copiedEntry struct {
	src, dst string
	info     os.FileInfo // of src, from before it was copied
}

// copyInto copies the item to the first free name. If anything goes
// wrong, the incomplete copy is removed.
func (c *copier) copyInto(it transferItem, info os.FileInfo) (string, error) {
	for n := 1; ; n++ {
		dst, err := it.dst(n, info.IsDir())
		if err != nil {
			return "", err
		}
		created, err := c.copy(it.src, dst, info)
		if !created && os.IsExist(err) {
			continue
		}
		if err != nil {
			if created {
				if rmErr := os.RemoveAll(dst); rmErr != nil {
					return "", fmt.Errorf("%w (and couldn't remove the incomplete copy %s)", err, dst)
				}
			}
			return "", err
		}

		// Folders get their details last and from the inside out: a read-only
		// one couldn't be filled, and filling one changes its date.
		for i := len(c.copied) - 1; i >= 0; i-- {
			if e := c.copied[i]; e.info.IsDir() {
				copyDetails(e.src, e.dst, e.info)
			}
		}
		return dst, nil
	}
}

// copy copies src to dst, which must not exist. created reports whether dst
// was made by this call, and so is ours to remove if there's an error.
func (c *copier) copy(src, dst string, info os.FileInfo) (created bool, err error) {
	if c.t.cancelled.Load() {
		return false, errCancelled
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return false, err
		}
		if err := os.Symlink(target, dst); err != nil {
			return false, err
		}
		c.copied = append(c.copied, copiedEntry{src, dst, info})
		return true, nil

	case info.IsDir():
		if err := os.Mkdir(dst, 0700); err != nil {
			return false, err
		}
		c.copied = append(c.copied, copiedEntry{src, dst, info})
		entries, err := os.ReadDir(src)
		if err != nil {
			return true, err
		}
		for _, e := range entries {
			child, err := e.Info()
			if err != nil {
				return true, err
			}
			if _, err := c.copy(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name()), child); err != nil {
				return true, err
			}
		}
		return true, nil

	case info.Mode().IsRegular():
		created, err := c.copyFile(src, dst)
		if err != nil {
			return created, err
		}
		copyDetails(src, dst, info)
		c.copied = append(c.copied, copiedEntry{src, dst, info})
		return true, nil
	}
	return false, fmt.Errorf("can't copy special file %s", filepath.Base(src))
}

func (c *copier) copyFile(src, dst string) (created bool, err error) {
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false, err
	}
	_, err = io.CopyBuffer(onlyWriter{out, c.t}, onlyReader{in}, make([]byte, 1<<20))
	// Some disks only report a failed write when the file is closed.
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return true, err
}

// onlyWriter and onlyReader hide the shortcuts io.CopyBuffer would otherwise
// take, which would skip counting bytes and checking for cancellation.
type onlyWriter struct {
	w io.Writer
	t *Transfer
}

func (w onlyWriter) Write(p []byte) (int, error) {
	if w.t.cancelled.Load() {
		return 0, errCancelled
	}
	n, err := w.w.Write(p)
	w.t.bytes.Add(int64(n))
	return n, err
}

type onlyReader struct{ io.Reader }

// copyDetails copies extended attributes (such as Finder tags), permissions
// and the modification date. Not every disk supports them all, so failures
// are ignored. The order matters: each step could undo or block the previous.
func copyDetails(src, dst string, info os.FileInfo) {
	copyXattrs(src, dst)
	_ = os.Chmod(dst, info.Mode().Perm())
	_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
}

// removeOriginals finishes a move between disks. It only removes what was
// copied, and only if it hasn't changed since. os.Remove refuses to remove
// folders with anything left in them, so new files are safe too.
func (c *copier) removeOriginals() error {
	var first error
	for i := len(c.copied) - 1; i >= 0; i-- {
		e := c.copied[i]
		now, err := os.Lstat(e.src)
		if err == nil {
			if !os.SameFile(now, e.info) ||
				!e.info.IsDir() && (now.Size() != e.info.Size() || !now.ModTime().Equal(e.info.ModTime())) {
				err = fmt.Errorf("%s changed during the move", filepath.Base(e.src))
			} else {
				err = os.Remove(e.src)
			}
		}
		if err != nil && first == nil {
			first = fmt.Errorf("copied, but the original wasn't fully removed: %w", err)
		}
	}
	return first
}
