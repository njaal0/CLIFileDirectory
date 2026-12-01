package fs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// skipContents are folders that are listed but never searched: large,
// generated, and rarely what anyone is looking for.
var skipContents = map[string]bool{
	".git": true, ".hg": true, ".svn": true,
	"node_modules": true, "__pycache__": true, ".venv": true,
	".cache": true, ".Trash": true,
}

// skipPaths returns folders that are only searched when starting inside them.
func skipPaths(goos, home string) map[string]bool {
	switch goos {
	case "darwin":
		// Slow, and macOS asks for access to other apps' data.
		return map[string]bool{filepath.Join(home, "Library"): home != ""}
	case "linux":
		// Not real files. There are enough of them to crowd out the rest.
		return map[string]bool{"/proc": true, "/sys": true}
	}
	return nil
}

// Found is one search result, with its path relative to the search root.
type Found struct {
	Rel   string
	IsDir bool
}

// FindStatus describes how far a search has come.
type FindStatus struct {
	Done       bool
	Truncated  bool // stopped at the limit with more left to find
	Unreadable int  // folders that couldn't be read
}

// Finder lists everything below a folder in the background. Results are
// collected with Drain, which never waits for the disk.
type Finder struct {
	stopped atomic.Bool

	mu      sync.Mutex
	pending []Found
	status  FindStatus
}

// StartFind starts searching below root, closest folders first, and stops
// after limit results. It doesn't follow symlinks, so it can't loop.
func StartFind(root string, showHidden bool, limit int) *Finder {
	f := &Finder{}
	go f.walk(root, showHidden, limit)
	return f
}

// Stop ends the search early.
func (f *Finder) Stop() { f.stopped.Store(true) }

// Drain returns what was found since the last call. Once the status says
// Done, there is nothing more to come.
func (f *Finder) Drain() ([]Found, FindStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	found := f.pending
	f.pending = nil
	return found, f.status
}

func (f *Finder) walk(root string, showHidden bool, limit int) {
	truncated := false
	defer func() {
		f.mu.Lock()
		f.status.Done, f.status.Truncated = true, truncated
		f.mu.Unlock()
	}()

	home, _ := os.UserHomeDir()
	skip := skipPaths(runtime.GOOS, home)

	count := 0
	queue := []string{""}
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		if f.stopped.Load() {
			return
		}
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			f.mu.Lock()
			f.status.Unreadable++
			f.mu.Unlock()
		}

		var batch []Found
		for _, e := range entries { // may be partly filled despite an error
			name := e.Name()
			if !showHidden && strings.HasPrefix(name, ".") {
				continue
			}
			if count == limit {
				truncated = true
				break
			}
			count++
			rel := filepath.Join(dir, name)
			batch = append(batch, Found{Rel: rel, IsDir: e.IsDir()})
			if e.IsDir() && !skipContents[name] && !skip[filepath.Join(root, rel)] {
				queue = append(queue, rel)
			}
		}
		f.mu.Lock()
		f.pending = append(f.pending, batch...)
		f.mu.Unlock()
		if truncated {
			return
		}
	}
}
