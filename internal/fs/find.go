package fs

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

const (
	maxLookups  = 8 // at the same time
	maxTimeouts = 3 // before giving up on lookups for the rest of a search
)

var lookupTimeout = 2 * time.Second // for one repository, shorter in tests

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
		// Library is slow, and macOS asks for access to other apps' data. The
		// disk with /Users and more is also at data, so all of it is there twice.
		const data = "/System/Volumes/Data"
		return map[string]bool{
			data:                                 true,
			filepath.Join(home, "Library"):       home != "",
			filepath.Join(data, home, "Library"): home != "",
		}
	case "linux":
		// Not real files. There are enough of them to crowd out the rest.
		return map[string]bool{"/proc": true, "/sys": true}
	}
	return nil
}

// LeftOut reports whether path is a folder that's only read when the user has
// gone into it.
func LeftOut(path string) bool {
	home, _ := os.UserHomeDir()
	return skipPaths(runtime.GOOS, home)[path]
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
	Ignored    bool // something was left out because it's ignored
}

// IgnoredFunc returns the ignored files and folders below dir, with paths
// relative to it. What's inside an ignored folder needn't be included. It
// should return nil if dir isn't in a repository, or if it can't tell.
type IgnoredFunc func(ctx context.Context, dir string) map[string]bool

// repo is what a lookup said about the folder it was made for.
type repo struct {
	base    string // relative to the search root
	ignored map[string]bool
}

func (r *repo) ignores(rel string) bool {
	if r == nil || len(r.ignored) == 0 {
		return false
	}
	if r.base != "" {
		rel = rel[len(r.base)+1:]
	}
	// On a Mac, git composes letters like å even if the disk doesn't.
	return r.ignored[rel] || runtime.GOOS == "darwin" && r.ignored[paths.Compose(rel)]
}

// folder is one that's still to be searched.
type folder struct {
	rel  string
	repo *repo // nil if it isn't known to be in one
}

// Finder lists everything below a folder in the background. Results are
// collected with Drain, which never waits for the disk.
type Finder struct {
	ctx  context.Context
	stop context.CancelFunc

	mu      sync.Mutex
	pending []Found
	status  FindStatus
}

// StartFind starts searching below root, closest folders first, and stops
// after limit results. It doesn't follow symlinks, so it can't loop.
//
// What ignored returns is left out, unless hidden files are shown. It's called
// for root and each repository below it, and may be nil.
func StartFind(root string, showHidden bool, limit int, ignored IgnoredFunc) *Finder {
	if showHidden {
		ignored = nil
	}
	f := &Finder{}
	f.ctx, f.stop = context.WithCancel(context.Background())
	go f.walk(root, showHidden, limit, ignored)
	return f
}

// Stop ends the search early, along with any lookups it's waiting for.
func (f *Finder) Stop() { f.stop() }

// Drain returns what was found since the last call. Once the status says
// Done, there is nothing more to come.
func (f *Finder) Drain() ([]Found, FindStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	found := f.pending
	f.pending = nil
	return found, f.status
}

func (f *Finder) walk(root string, showHidden bool, limit int, ignored IgnoredFunc) {
	truncated := false
	defer func() {
		f.stop() // lookups may be left if we stopped at the limit
		f.mu.Lock()
		f.status.Done, f.status.Truncated = true, truncated
		f.mu.Unlock()
	}()

	home, _ := os.UserHomeDir()
	skip := skipPaths(runtime.GOOS, home)

	var queue []folder
	waiting := 0 // lookups that haven't been received
	lookups := make(chan folder)
	slots := make(chan struct{}, maxLookups)
	timeout := lookupTimeout
	var timeouts atomic.Int32
	lookUp := func(dir folder) {
		waiting++
		go func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-f.ctx.Done():
				return
			}
			dir.repo = &repo{base: dir.rel}
			if timeouts.Load() < maxTimeouts { // or the rest would likely stall too
				ctx, cancel := context.WithTimeout(f.ctx, timeout)
				defer cancel()
				dir.repo.ignored = ignored(ctx, filepath.Join(root, dir.rel))
				if ctx.Err() == context.DeadlineExceeded {
					timeouts.Add(1)
				}
			}
			select {
			case lookups <- dir:
			case <-f.ctx.Done():
			}
		}()
	}
	// next prefers repositories that are ready, as they've waited the longest.
	next := func() (folder, bool) {
		if len(queue) > 0 {
			select {
			case dir := <-lookups:
				waiting--
				return dir, true
			default:
			}
			dir := queue[0]
			queue = queue[1:]
			return dir, true
		}
		if waiting == 0 {
			return folder{}, false
		}
		select {
		case dir := <-lookups:
			waiting--
			return dir, true
		case <-f.ctx.Done():
			return folder{}, false
		}
	}

	if ignored != nil {
		lookUp(folder{}) // root may be somewhere inside a repository
	} else {
		queue = []folder{{}}
	}
	count := 0
	for {
		dir, ok := next()
		if !ok || f.ctx.Err() != nil {
			return
		}
		entries, err := os.ReadDir(filepath.Join(root, dir.rel))
		// Search elsewhere while waiting to hear what a repository ignores.
		lookedUp := dir.repo != nil && dir.repo.base == dir.rel
		if ignored != nil && !lookedUp && slices.ContainsFunc(entries, isDotGit) {
			lookUp(dir)
			continue
		}
		if err != nil {
			f.mu.Lock()
			f.status.Unreadable++
			f.mu.Unlock()
		}

		var batch []Found
		leftOut := false
		for _, e := range entries { // may be partly filled despite an error
			name := e.Name()
			if !showHidden && strings.HasPrefix(name, ".") {
				continue
			}
			rel := filepath.Join(dir.rel, name)
			if dir.repo.ignores(rel) {
				leftOut = true
				continue
			}
			if count == limit {
				truncated = true
				break
			}
			count++
			batch = append(batch, Found{Rel: rel, IsDir: e.IsDir()})
			if e.IsDir() && !skipContents[name] && !skip[filepath.Join(root, rel)] {
				queue = append(queue, folder{rel, dir.repo})
			}
		}
		f.mu.Lock()
		f.pending = append(f.pending, batch...)
		f.status.Ignored = f.status.Ignored || leftOut
		f.mu.Unlock()
		if truncated {
			return
		}
	}
}

func isDotGit(e os.DirEntry) bool { return e.Name() == ".git" }
