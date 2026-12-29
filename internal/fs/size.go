package fs

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
)

const (
	maxSizing = 4   // folders added up at the same time, so a slow one doesn't hold up the rest
	readBatch = 256 // names read at a time, since some folders have millions
)

// Size is how much there is in a folder.
type Size struct {
	Bytes   int64 // so far, if it isn't Done
	Done    bool
	Partial bool // something couldn't be read, so there may be more
}

// SizeStatus describes how far a Sizer has come.
type SizeStatus struct {
	Done bool // nothing more is coming, because it's finished or was stopped
	// Sizes has the paths that were started on, as they were given.
	Sizes map[string]Size
}

// Sizer adds up what's in some folders in the background.
type Sizer struct {
	ctx  context.Context
	stop context.CancelFunc

	mu    sync.Mutex
	sizes map[string]*Size
	done  bool
}

// StartSizes starts adding up the size of everything in each of paths, hidden
// files included, in roughly the order given. As in Entry, it's the length of
// files that counts, not the space they take up on disk.
//
// Symlinks aren't followed. A file with several hard links counts once for
// each of paths that it's in. Folders that are LeftOut aren't read, unless
// they're one of paths, and make a size Partial.
func StartSizes(paths []string) *Sizer {
	s := &Sizer{sizes: map[string]*Size{}}
	s.ctx, s.stop = context.WithCancel(context.Background())
	go s.run(slices.Clone(paths))
	return s
}

// Stop ends the counting early. Sizes that aren't Done by then never will be.
func (s *Sizer) Stop() { s.stop() }

// Status returns the sizes so far. It never waits for the disk.
func (s *Sizer) Status() SizeStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	sizes := make(map[string]Size, len(s.sizes))
	for path, size := range s.sizes {
		sizes[path] = *size
	}
	return SizeStatus{Done: s.done, Sizes: sizes}
}

func (s *Sizer) run(paths []string) {
	slots := make(chan struct{}, maxSizing)
	var wg sync.WaitGroup
	for _, path := range paths {
		select {
		case slots <- struct{}{}:
		case <-s.ctx.Done():
		}
		if s.ctx.Err() != nil {
			break
		}
		size := &Size{}
		s.mu.Lock()
		_, again := s.sizes[path]
		if !again {
			s.sizes[path] = size
		}
		s.mu.Unlock()
		if again {
			<-slots
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			s.count(path, size)
		}()
	}
	wg.Wait()
	s.stop()
	s.mu.Lock()
	s.done = true
	s.mu.Unlock()
}

// count adds up path into size, which others may read under s.mu meanwhile.
func (s *Sizer) count(path string, size *Size) {
	add := func(n int64) {
		s.mu.Lock()
		size.Bytes += n
		s.mu.Unlock()
	}
	complete, leftOut := true, false
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		complete = false
	case notReal(runtime.GOOS, path):
	case !info.IsDir():
		add(lengthOf(info))
	default:
		// Only folders, and files with several links, can turn up again. On a
		// Mac, /Users is also in /System/Volumes/Data, for one.
		seen := map[fileID]bool{}
		if id, _, ok := idOf(info); ok {
			seen[id] = true
		}
		complete = readTree(path, func(path string, info os.FileInfo) bool {
			if info.IsDir() && notReal(runtime.GOOS, path) {
				return false
			}
			if info.IsDir() && LeftOut(path) {
				leftOut = true
				return false
			}
			if id, links, ok := idOf(info); ok && (info.IsDir() || links > 1) {
				if seen[id] {
					return false
				}
				seen[id] = true
			}
			if !info.IsDir() {
				add(lengthOf(info))
			}
			return true
		}, func() bool { return s.ctx.Err() != nil })
	}
	s.mu.Lock()
	size.Partial = !complete || leftOut
	size.Done = s.ctx.Err() == nil
	s.mu.Unlock()
}

// notReal reports whether path is in one of the folders on Linux that only
// look like files. One of them, /proc/kcore, seems to be 128 TB.
func notReal(goos, path string) bool {
	if goos != "linux" {
		return false
	}
	for path = filepath.Clean(path); ; path = filepath.Dir(path) {
		if path == "/proc" || path == "/sys" {
			return true
		}
		if path == filepath.Dir(path) {
			return false
		}
	}
}

// lengthOf returns the size of a file or symlink. For devices and the like it
// means something else, if anything.
func lengthOf(info os.FileInfo) int64 {
	if t := info.Mode().Type(); t != 0 && t != os.ModeSymlink {
		return 0
	}
	return info.Size()
}

// readTree calls visit for everything below dir, until stopped says so. For a
// folder, visit decides whether to go into it. Symlinks aren't followed. The
// result is false if something couldn't be read.
//
// Only the names of folders that are still to be read are kept in memory.
func readTree(dir string, visit func(path string, info os.FileInfo) bool, stopped func() bool) bool {
	complete := true
	queue := []string{dir}
	for len(queue) > 0 {
		// The last one first, as that keeps the queue short.
		dir := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if stopped() {
			return complete
		}
		err := readBatches(dir, func(entries []os.DirEntry) bool {
			for _, e := range entries {
				if stopped() {
					return false
				}
				info, err := e.Info()
				if err != nil {
					// Something deleted in the meantime isn't missing.
					complete = complete && errors.Is(err, os.ErrNotExist)
					continue
				}
				path := filepath.Join(dir, e.Name())
				if visit(path, info) && info.IsDir() {
					queue = append(queue, path)
				}
			}
			return true
		})
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			complete = false
		}
	}
	return complete
}

// readBatches reads a folder a little at a time, until use returns false.
func readBatches(dir string, use func([]os.DirEntry) bool) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		entries, err := f.ReadDir(readBatch)
		if !use(entries) || err == io.EOF { // entries may be partly filled despite an error
			return nil
		}
		if err != nil {
			return err
		}
	}
}
