package fs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func find(t *testing.T, root string, hidden bool, limit int) ([]string, FindStatus) {
	t.Helper()
	return findWith(t, StartFind(root, hidden, limit, nil))
}

func findWith(t *testing.T, f *Finder) ([]string, FindStatus) {
	t.Helper()
	var out []string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		found, status := f.Drain()
		for _, x := range found {
			out = append(out, filepath.ToSlash(x.Rel))
		}
		if status.Done {
			return out, status
		}
	}
	t.Fatal("search didn't finish")
	return nil, FindStatus{}
}

func tree(t *testing.T, root string, files ...string) {
	t.Helper()
	for _, f := range files {
		path := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		write(t, path, "")
	}
}

func TestFind(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a/deep/x", "b", "node_modules/pkg/y", ".hidden/z", ".git/config")
	if err := os.Symlink(root, filepath.Join(root, "loop")); err != nil {
		t.Skip("symlinks not supported:", err)
	}

	got, status := find(t, root, false, 100)
	// Closest first; node_modules is listed but not searched, and the link
	// back to the root isn't followed.
	if want := []string{"a", "b", "loop", "node_modules", "a/deep", "a/deep/x"}; !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	if status.Truncated || status.Unreadable != 0 {
		t.Errorf("status %+v", status)
	}

	got, _ = find(t, root, true, 100)
	if !slices.Contains(got, ".hidden/z") || slices.Contains(got, ".git/config") {
		t.Errorf("with hidden files: %v", got)
	}
}

func TestFindLimit(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a", "b", "c")
	if got, status := find(t, root, false, 2); len(got) != 2 || !status.Truncated {
		t.Errorf("limit 2: %v %+v", got, status)
	}
	if got, status := find(t, root, false, 3); len(got) != 3 || status.Truncated {
		t.Errorf("limit 3: %v %+v", got, status)
	}
}

func TestFindCountsUnreadableFolders(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("needs a normal Unix user")
	}
	root := t.TempDir()
	tree(t, root, "locked/x", "open/y")
	locked := filepath.Join(root, "locked")
	os.Chmod(locked, 0)
	defer os.Chmod(locked, 0755)
	got, status := find(t, root, false, 100)
	if status.Unreadable != 1 || !slices.Contains(got, "open/y") {
		t.Errorf("%v %+v", got, status)
	}
}

func TestFindSkipsMacLibraryOnlyFromAbove(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	tree(t, home, "Library/x", "Projects/Library/y")
	got, _ := find(t, home, false, 100)
	if slices.Contains(got, "Library/x") || !slices.Contains(got, "Projects/Library/y") {
		t.Errorf("from home: %v", got)
	}
	if got, _ = find(t, filepath.Join(home, "Library"), false, 100); !slices.Equal(got, []string{"x"}) {
		t.Errorf("from inside Library: %v", got)
	}
}

func TestSkipPaths(t *testing.T) {
	if s := skipPaths("linux", "/home/me"); !s["/proc"] || !s["/sys"] || s["/home/me/Library"] {
		t.Errorf("linux: %v", s)
	}
	if s := skipPaths("darwin", "/Users/me"); !s["/Users/me/Library"] || s["/proc"] {
		t.Errorf("darwin: %v", s)
	}
	if s := skipPaths("darwin", ""); s["Library"] {
		t.Error("skips a relative Library when there's no home folder")
	}
}

// ignore makes a lookup out of the ignored paths for each folder.
func ignore(byDir map[string][]string) IgnoredFunc {
	return func(_ context.Context, dir string) map[string]bool {
		ignored := map[string]bool{}
		for _, path := range byDir[dir] {
			ignored[path] = true
		}
		return ignored
	}
}

func TestFindLeavesOutIgnored(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "one/.git/x", "one/dist/a", "one/src/b", "one/src/c.log", "one/lib/.git", "one/lib/dist/d", "two/.git/x", "two/dist/e", "two/f")
	lookup := ignore(map[string][]string{
		root:                              {"one/src/b"}, // replaced by what "one" says itself
		filepath.Join(root, "one"):        {"dist", "src/c.log", "lib/dist/d"},
		filepath.Join(root, "two"):        {"f"},
		filepath.Join(root, "one", "src"): {"b"}, // not a repository, so not asked
	})

	got, status := findWith(t, StartFind(root, false, 100, lookup))
	slices.Sort(got)
	want := []string{"one", "one/lib", "one/lib/dist", "one/lib/dist/d", "one/src", "one/src/b", "two", "two/dist", "two/dist/e"}
	if !slices.Equal(got, want) || !status.Ignored {
		t.Errorf("got %v %+v", got, status)
	}

	// Ignored items don't count towards the limit.
	if got, status = findWith(t, StartFind(root, false, len(want), lookup)); len(got) != len(want) || status.Truncated {
		t.Errorf("limit: %v %+v", got, status)
	}
	// Hidden files come with ignored ones.
	if got, status = findWith(t, StartFind(root, true, 100, lookup)); !slices.Contains(got, "one/dist/a") || !slices.Contains(got, "two/f") || status.Ignored {
		t.Errorf("with hidden files: %v %+v", got, status)
	}
	if got, status = find(t, root, false, 100); !slices.Contains(got, "one/dist/a") || status.Ignored {
		t.Errorf("no lookup: %v %+v", got, status)
	}
}

func TestFindComparesComposedNamesOnMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	root := t.TempDir()
	tree(t, root, "bla\u030a/x", "y")
	got, _ := findWith(t, StartFind(root, false, 100, ignore(map[string][]string{root: {"bl\u00e5"}})))
	if !slices.Equal(got, []string{"y"}) {
		t.Errorf("got %q", got)
	}
}

// slowIn never answers for the folder called name, until it's told to stop.
func slowIn(name string, stopped chan<- struct{}) IgnoredFunc {
	return func(ctx context.Context, dir string) map[string]bool {
		if filepath.Base(dir) == name {
			<-ctx.Done()
			close(stopped)
		}
		return nil
	}
}

func TestSlowLookupDoesNotDelayTheRest(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a/.git/x", "a/in", "b/deep/y")
	stopped := make(chan struct{})
	start := time.Now()
	f := StartFind(root, false, 100, slowIn("a", stopped))
	defer f.Stop()

	var got []string
	for !slices.Contains(got, filepath.Join("b", "deep", "y")) {
		found, status := f.Drain()
		for _, x := range found {
			got = append(got, x.Rel)
		}
		select {
		case <-stopped:
			t.Fatal("waited for the lookup")
		default:
		}
		if status.Done {
			t.Fatal("finished without waiting for the lookup")
		}
		time.Sleep(time.Millisecond)
	}

	// It's given up on, and then everything is searched.
	rest, status := findWith(t, f)
	if !slices.Equal(rest, []string{"a/in"}) || status.Ignored {
		t.Errorf("%v %+v", rest, status)
	}
	if d := time.Since(start); d < lookupTimeout {
		t.Errorf("gave up after %v", d)
	}
}

func TestFindGivesUpOnLookupsThatStall(t *testing.T) {
	old := lookupTimeout
	lookupTimeout = 50 * time.Millisecond
	t.Cleanup(func() { lookupTimeout = old })

	root := t.TempDir()
	const repos = 5 * maxLookups
	for i := range repos {
		tree(t, root, fmt.Sprintf("r%d/.git/x", i), fmt.Sprintf("r%d/in", i))
	}
	var calls atomic.Int32
	got, status := findWith(t, StartFind(root, false, 1000, func(ctx context.Context, dir string) map[string]bool {
		if dir == root {
			return nil
		}
		calls.Add(1)
		<-ctx.Done()
		return nil
	}))
	if len(got) != 2*repos || status.Ignored { // each folder and its file
		t.Errorf("found %d, %+v", len(got), status)
	}
	// Lookups that had already started when the limit was reached may finish.
	if n := calls.Load(); n < maxTimeouts || n >= maxTimeouts+maxLookups {
		t.Errorf("%d lookups", n)
	}
}

func TestStopEndsLookups(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a/.git/x", "b")
	stopped := make(chan struct{})
	f := StartFind(root, false, 100, slowIn("a", stopped))
	for found, _ := f.Drain(); len(found) == 0; found, _ = f.Drain() {
		time.Sleep(time.Millisecond)
	}
	f.Stop()
	select {
	case <-stopped:
	case <-time.After(lookupTimeout / 2):
		t.Fatal("the lookup is still running")
	}
	if got, status := findWith(t, f); len(got) != 0 || !status.Done {
		t.Errorf("%v %+v", got, status)
	}
}

func TestLimitReachedDuringLookup(t *testing.T) {
	root := t.TempDir()
	tree(t, root, "a/.git/x", "a/in", "b")
	got, status := findWith(t, StartFind(root, false, 1, slowIn("a", make(chan struct{}))))
	// "a" fills the limit, and "b" is one more, so nothing waits for "a".
	if !slices.Equal(got, []string{"a"}) || !status.Truncated {
		t.Errorf("%v %+v", got, status)
	}
	// Here only what's in "a" is over the limit, so it has to be waited for.
	root = t.TempDir()
	tree(t, root, "a/.git/x", "a/in", "a/out")
	got, status = findWith(t, StartFind(root, false, 2, ignore(map[string][]string{filepath.Join(root, "a"): {"out"}})))
	if !slices.Equal(got, []string{"a", "a/in"}) || status.Truncated || !status.Ignored {
		t.Errorf("%v %+v", got, status)
	}
}

func TestStopAtAnyTimeLeavesNoGoroutines(t *testing.T) {
	root := t.TempDir()
	for i := range 3 * maxLookups {
		tree(t, root, fmt.Sprintf("r%02d/.git/x", i), fmt.Sprintf("r%02d/d/f", i))
	}
	// Some repositories answer at once, and some only when given up on.
	lookup := func(ctx context.Context, dir string) map[string]bool {
		if strings.HasSuffix(dir, "1") {
			<-ctx.Done()
		}
		return nil
	}
	before := runtime.NumGoroutine()
	for i := range 100 {
		f := StartFind(root, false, 1+i*7%200, lookup)
		time.Sleep(time.Duration(i%20) * 100 * time.Microsecond)
		f.Stop()
		f.Stop() // stopping twice is harmless
		findWith(t, f)
	}
	for deadline := time.Now().Add(lookupTimeout / 2); runtime.NumGoroutine() > before; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines left behind", runtime.NumGoroutine()-before)
		}
	}
}

// On a Mac, the home folder can also be reached through /System/Volumes/Data.
func TestMacDataDiskIsLeftOut(t *testing.T) {
	const data = "/System/Volumes/Data"
	s := skipPaths("darwin", "/Users/me")
	if !s[data] || !s[data+"/Users/me/Library"] || s[data+"/Users/me"] || s["/System/Volumes"] {
		t.Errorf("got %v", s)
	}
	if s := skipPaths("darwin", ""); !s[data] || s[data+"/Library"] {
		t.Errorf("without a home folder: %v", s)
	}
	if s := skipPaths("linux", "/home/me"); s[data] {
		t.Errorf("linux: %v", s)
	}

	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(data, home)
	if runtime.GOOS != "darwin" || !exists(inside) {
		t.Skip("the temporary folder isn't on such a disk")
	}
	t.Setenv("HOME", home)
	tree(t, home, "Library/x", "docs/y")
	write(t, filepath.Join(home, "Library", "x"), "12345")
	write(t, filepath.Join(home, "docs", "y"), "123")
	if got, _ := find(t, inside, false, 100); slices.Contains(got, "Library/x") || !slices.Contains(got, "docs/y") {
		t.Errorf("from inside: %v", got)
	}
	if got := sizes(t, inside)[inside]; got != (Size{Bytes: 3, Done: true, Partial: true}) {
		t.Errorf("size from inside: %+v", got)
	}
}
