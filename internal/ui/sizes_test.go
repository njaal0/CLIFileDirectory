package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

// fakeSizer has only the sizes a test gives it.
type fakeSizer struct {
	paths   []string
	sizes   map[string]fs.Size
	stopped bool
}

func (f *fakeSizer) Status() fs.SizeStatus { return fs.SizeStatus{Sizes: f.sizes} }
func (f *fakeSizer) Stop()                 { f.stopped = true }

// give finishes the folder called name.
func (f *fakeSizer) give(name string, size fs.Size) {
	for _, path := range f.paths {
		if filepath.Base(path) == name {
			size.Done = true
			f.sizes[path] = size
		}
	}
}

func (f *fakeSizer) names() string {
	var names []string
	for _, path := range f.paths {
		names = append(names, filepath.Base(path))
	}
	return strings.Join(names, " ")
}

// fakeSizes makes counting start sizers that end up in the returned list.
func fakeSizes(t *testing.T) *[]*fakeSizer {
	t.Helper()
	old := startSizes
	t.Cleanup(func() { startSizes = old })
	var started []*fakeSizer
	startSizes = func(paths []string) sizer {
		f := &fakeSizer{paths: paths, sizes: map[string]fs.Size{}}
		started = append(started, f)
		return f
	}
	return &started
}

// sizesModel has the folders a, b, c and sub, and one file.
func sizesModel(t *testing.T) (*Model, string, *[]*fakeSizer) {
	t.Helper()
	m, dir := newTestModel(t, 1)
	for _, name := range []string{"a", "b", "c"} {
		os.Mkdir(filepath.Join(dir, name), 0755)
	}
	m.reload("a")
	return m, dir, fakeSizes(t)
}

func tickSizes(m *Model) { m.Update(sizesTickMsg{}) }

func listed(m *Model) string {
	var names []string
	for _, e := range m.Entries {
		names = append(names, e.Name)
	}
	return strings.Join(names, " ")
}

// sizeOf is what the row for name shows as its size.
func sizeOf(t *testing.T, m *Model, name string) string {
	t.Helper()
	i := m.indexOf(name)
	if i < 0 {
		t.Fatalf("%s isn't listed", name)
	}
	return m.folderSizeText(m.Entries[i])
}

// allSizes shows sizes and gives the folders 1, 3, 2 and 0 bytes.
func allSizes(t *testing.T, m *Model, started *[]*fakeSizer) {
	t.Helper()
	m.Update(keys("z"))
	for i, name := range []string{"a", "b", "c", "sub"} {
		(*started)[0].give(name, fs.Size{Bytes: []int64{1, 3, 2, 0}[i]})
	}
	tickSizes(m)
	if m.countingSizes() {
		t.Fatal("still counting")
	}
}

func TestFolderSizes(t *testing.T) {
	m, dir := newTestModel(t, 1)
	os.MkdirAll(filepath.Join(dir, "sub", "deep"), 0755)
	os.WriteFile(filepath.Join(dir, "sub", "deep", "x"), make([]byte, 3<<10), 0644)
	m.reload("sub")
	if strings.Contains(ansi.Strip(m.View()), "3.0 KB") {
		t.Error("shown without asking")
	}
	m.Update(keys("z"))
	for deadline := time.Now().Add(10 * time.Second); m.countingSizes(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("didn't finish")
		}
		tickSizes(m)
	}
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if !strings.Contains(lines[2], "3.0 KB") || !strings.Contains(lines[len(lines)-2], "3.0 KB") {
		t.Errorf("not in the list and the status line:\n%s", strings.Join(lines, "\n"))
	}
	m.Update(keys("z"))
	if strings.Contains(ansi.Strip(m.View()), "3.0 KB") || m.sizes.shown {
		t.Error("not hidden")
	}
}

func TestSizesAppearAsTheyCome(t *testing.T) {
	m, dir, started := sizesModel(t)
	if err := os.Symlink(filepath.Join(dir, "a"), filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks not supported:", err)
	}
	m.reload("a")
	m.Update(keys("z"))
	s := (*started)[0]
	if s.names() != "a b c sub" { // not the link, and not what's hidden
		t.Errorf("counting %s", s.names())
	}
	s.sizes[filepath.Join(dir, "a")] = fs.Size{Bytes: 7} // so far
	s.give("b", fs.Size{Bytes: 32 << 30 / 10, Partial: true})
	tickSizes(m)
	for name, want := range map[string]string{"a": "…", "b": "3.2 GB+", "c": "…", "link": ""} {
		if got := sizeOf(t, m, name); got != want {
			t.Errorf("%s shows %q, want %q", name, got, want)
		}
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "adding up folder sizes… ") || !strings.Contains(v, "3.2 GB+") {
		t.Errorf("not shown:\n%s", v)
	}
	m.setInfo("something else")
	if v := ansi.Strip(m.View()); strings.Contains(v, "adding up folder") || !strings.Contains(v, "something else") {
		t.Errorf("hides a message:\n%s", v)
	}

	// The note gives way to what's about the current item.
	m.clearMessage()
	if v := ansi.Strip(m.viewStatus(40)); strings.Contains(v, "adding up") || !strings.Contains(v, "1/6") {
		t.Errorf("narrow: %q", v)
	}
}

func TestSizesOnlyTickWhileCounting(t *testing.T) {
	m, _, started := sizesModel(t)
	if m.syncSizes() != nil {
		t.Error("ticks without sizes")
	}
	m.handle(keys("z"))
	if m.syncSizes() == nil || m.syncSizes() != nil {
		t.Error("there should be one tick at a time")
	}
	for _, name := range []string{"a", "b", "c", "sub"} {
		(*started)[0].give(name, fs.Size{})
	}
	m.handle(sizesTickMsg{})
	if m.syncSizes() != nil {
		t.Error("still ticks")
	}
}

func TestSizesOnScreenComeFirst(t *testing.T) {
	m, dir := newTestModel(t, 0)
	for i := range 40 {
		os.Mkdir(filepath.Join(dir, fmt.Sprintf("d%02d", i)), 0755)
	}
	m.reload("d30")
	started := fakeSizes(t)
	first := m.Entries[m.ScrollOffset].Name
	m.Update(keys("z"))
	s := (*started)[0]
	if m.ScrollOffset == 0 || filepath.Base(s.paths[0]) != first || len(s.paths) != 41 {
		t.Errorf("started with %s, want %s first of %d", s.names(), first, len(m.Entries))
	}
}

func TestSortingByFolderSize(t *testing.T) {
	m, _, started := sizesModel(t)
	m.Update(keys("s"))
	m.Update(keys("s"))
	m.reload("c")
	m.Update(keys("z"))
	s := (*started)[0]
	s.give("c", fs.Size{Bytes: 5})
	s.give("b", fs.Size{Bytes: 9})
	s.give("a", fs.Size{Bytes: 1})
	tickSizes(m)
	if listed(m) != "a b c sub file00.txt" {
		t.Errorf("sorted before all are done: %s", listed(m))
	}
	preview := m.preview.id
	s.give("sub", fs.Size{Bytes: 7})
	tickSizes(m)
	if listed(m) != "b sub c a file00.txt" || selectedName(m) != "c" || m.preview.id != preview {
		t.Errorf("got %s, cursor on %q", listed(m), selectedName(m))
	}
	m.Update(keys("S"))
	if listed(m) != "a c sub b file00.txt" || selectedName(m) != "c" {
		t.Errorf("reversed: %s, cursor on %q", listed(m), selectedName(m))
	}

	// Counting again keeps the order until that's done too.
	m.Update(keyCtrlR)
	if listed(m) != "a c sub b file00.txt" || sizeOf(t, m, "a") != "…" || len(*started) != 2 {
		t.Errorf("counting again: %s, a shows %q", listed(m), sizeOf(t, m, "a"))
	}
	for i, name := range []string{"a", "b", "c", "sub"} {
		(*started)[1].give(name, fs.Size{Bytes: int64(i)})
	}
	tickSizes(m)
	if listed(m) != "a b c sub file00.txt" {
		t.Errorf("counted again: %s", listed(m))
	}

	m.Update(keys("S"))
	m.Update(keys("z"))
	if listed(m) != "a b c sub file00.txt" || selectedName(m) != "c" {
		t.Errorf("hidden: %s, cursor on %q", listed(m), selectedName(m))
	}
}

func TestSizesOnlyMatterWhenSortingBySize(t *testing.T) {
	m, _, started := sizesModel(t)
	allSizes(t, m, started)
	if listed(m) != "a b c sub file00.txt" {
		t.Errorf("by name: %s", listed(m))
	}
	m.Update(keys("s"))
	m.Update(keys("s"))
	if listed(m) != "b c a sub file00.txt" {
		t.Errorf("by size: %s", listed(m))
	}
}

func TestEscStopsSizes(t *testing.T) {
	m, _, started := sizesModel(t)
	m.Update(keys("c")) // on the clipboard, which esc clears last
	m.Update(keys("z"))
	(*started)[0].give("b", fs.Size{Bytes: 2})
	tickSizes(m)
	space(m)
	press(m, tea.KeyEsc)
	if len(m.marks) != 0 || !m.countingSizes() {
		t.Fatal("first esc should only unselect")
	}
	if v := ansi.Strip(m.viewFooter(100)); !strings.Contains(v, "esc stop adding up") {
		t.Errorf("footer %q", v)
	}
	press(m, tea.KeyEsc)
	if m.countingSizes() || !(*started)[0].stopped || len(m.clipboard.paths) != 1 || m.message != "stopped adding up · z continues" {
		t.Errorf("not stopped, msg %q", m.message)
	}
	m.Update(tea.FocusMsg{})
	if sizeOf(t, m, "b") != "2 B" || sizeOf(t, m, "a") != "" || len(*started) != 1 {
		t.Errorf("b shows %q, a shows %q", sizeOf(t, m, "b"), sizeOf(t, m, "a"))
	}
	press(m, tea.KeyEsc)
	if len(m.clipboard.paths) != 0 {
		t.Error("third esc should clear the clipboard")
	}
	m.Update(keys("z"))
	if len(*started) != 2 || (*started)[1].names() != "a c sub" || sizeOf(t, m, "b") != "2 B" {
		t.Errorf("didn't continue: %d started", len(*started))
	}
}

func TestLeavingStopsSizes(t *testing.T) {
	m, dir, started := sizesModel(t)
	m.Update(keys("z"))
	m.navigate(filepath.Join(dir, "sub"), "")
	if !(*started)[0].stopped || m.sizes.shown {
		t.Error("still counting")
	}
	m.Update(keys("-"))
	tickSizes(m)
	if sizeOf(t, m, "a") != "" || len(*started) != 1 {
		t.Error("started again")
	}
}

func TestQuittingStopsSizes(t *testing.T) {
	for _, key := range []tea.KeyMsg{keys("q"), keyCtrlC} {
		m, _, started := sizesModel(t)
		m.Update(keys("z"))
		m.Update(key)
		if !(*started)[0].stopped || m.countingSizes() {
			t.Errorf("%s: still counting", key)
		}
	}
}

func TestRefreshCountsOnlyWhatHasChanged(t *testing.T) {
	m, dir, started := sizesModel(t)
	allSizes(t, m, started)
	m.Update(refocus(m)())
	if len(*started) != 1 {
		t.Fatal("counted again without a change")
	}
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(dir, "b"), later, later)
	os.Mkdir(filepath.Join(dir, "new"), 0755)
	os.Remove(filepath.Join(dir, "c"))
	m.Update(refocus(m)())
	if len(*started) != 2 || (*started)[1].names() != "b new" {
		t.Fatalf("%d started", len(*started))
	}
	if sizeOf(t, m, "a") != "1 B" || sizeOf(t, m, "b") != "…" || sizeOf(t, m, "new") != "…" {
		t.Errorf("a shows %q, b shows %q", sizeOf(t, m, "a"), sizeOf(t, m, "b"))
	}

	// A folder that changes while it's counted is counted again, and what the
	// first count says no longer matters.
	later = later.Add(time.Hour)
	os.Chtimes(filepath.Join(dir, "b"), later, later)
	m.reload("")
	(*started)[1].give("b", fs.Size{Bytes: 100})
	tickSizes(m)
	if len(*started) != 3 || (*started)[2].names() != "b" || sizeOf(t, m, "b") != "…" {
		t.Errorf("%d started, b shows %q", len(*started), sizeOf(t, m, "b"))
	}
}

// The date of a folder doesn't show what happens deeper down in it.
func TestJobsCountChangedFoldersAgain(t *testing.T) {
	tempTrash(t)
	m, dir, started := sizesModel(t)
	deep := filepath.Join(dir, "a", "x", "y")
	os.MkdirAll(deep, 0755)
	os.MkdirAll(filepath.Join(dir, "b", "x", "y"), 0755)
	os.WriteFile(filepath.Join(deep, "file"), []byte("x"), 0644)
	m.reload("a")
	allSizes(t, m, started)
	last := func() string { return (*started)[len(*started)-1].names() }

	// Copying changes only where it's copied to.
	job := &transferJob{srcs: []string{filepath.Join(deep, "file")}, start: m.location()}
	job.transfer = fs.StartTransfer(job.srcs, filepath.Join(dir, "b", "x", "y"), false)
	m.job = job
	finishJob(t, m)
	if len(*started) != 2 || last() != "b" || sizeOf(t, m, "a") != "1 B" {
		t.Errorf("copy: %d started, last %s", len(*started), last())
	}
	// Moving changes both.
	job = &transferJob{srcs: []string{filepath.Join(deep, "file")}, move: true, start: m.location()}
	job.transfer = fs.StartTransfer(job.srcs, filepath.Join(dir, "c"), true)
	m.job = job
	finishJob(t, m)
	names := strings.Fields((*started)[len(*started)-1].names())
	if !slices.Contains(names, "a") || !slices.Contains(names, "c") || slices.Contains(names, "sub") {
		t.Errorf("move: %v", names)
	}
	// So does undoing it.
	n := len(*started)
	undo(t, m)
	if len(*started) != n+1 || last() != "a c" {
		t.Errorf("undo: %s", last())
	}
	// Deleting a folder needs no counting, and renaming one only that.
	n = len(*started)
	m.reload("sub")
	m.Update(keys("d"))
	m.Update(keys("y"))
	if len(*started) != n || m.indexOf("sub") >= 0 {
		t.Errorf("delete: %s, msg %q", last(), m.message)
	}
	m.reload("c")
	rename(m, "d")
	if len(*started) != n+1 || last() != "d" {
		t.Errorf("rename: %s", last())
	}
}

func TestSizesAfterTheCurrentFolderIsRenamed(t *testing.T) {
	m, dir := newTestModel(t, 0)
	os.Mkdir(filepath.Join(dir, "sub", "inner"), 0755)
	m.reload("sub")
	finish := leaveRename(t, m, "moved")
	started := fakeSizes(t)
	m.navigate(filepath.Join(dir, "sub"), "")
	m.Update(keys("z"))
	finish()
	if len(*started) != 2 || !(*started)[0].stopped || (*started)[1].paths[0] != filepath.Join(dir, "moved", "inner") {
		t.Errorf("%d started", len(*started))
	}
}

func TestShowingHiddenFoldersCountsThem(t *testing.T) {
	m, dir, started := sizesModel(t)
	os.Mkdir(filepath.Join(dir, ".git"), 0755)
	m.reload("")
	allSizes(t, m, started)
	m.Update(keys("."))
	if len(*started) != 2 || (*started)[1].names() != ".git" {
		t.Errorf("%d started", len(*started))
	}
}

func TestLibraryIsLeftOut(t *testing.T) {
	m, dir, started := sizesModel(t)
	t.Setenv("HOME", dir)
	library := filepath.Join(dir, "Library")
	if !fs.LeftOut(library) {
		t.Skip("only on macOS")
	}
	os.Mkdir(library, 0755)
	m.reload("")
	m.Update(keys("z"))
	if (*started)[0].names() != "a b c sub" || sizeOf(t, m, "Library") != "–" {
		t.Errorf("counting %s, shows %q", (*started)[0].names(), sizeOf(t, m, "Library"))
	}
	m.Update(keyCtrlR)
	if (*started)[1].names() != "a b c sub" || sizeOf(t, m, "Library") != "–" {
		t.Errorf("counting %s after ctrl+r", (*started)[1].names())
	}
}

func TestSizesFitTheirColumn(t *testing.T) {
	m, dir := newTestModel(t, 0)
	name := strings.Repeat("long", 30)
	os.Mkdir(filepath.Join(dir, name), 0755)
	os.WriteFile(filepath.Join(dir, "file"), nil, 0644)
	started := fakeSizes(t)
	m.reload(name)
	m.Update(keys("z"))
	(*started)[0].give(name, fs.Size{Bytes: 1<<40 - 1<<27, Partial: true})
	tickSizes(m)
	m.Entries[m.indexOf("file")].Size = 1<<40 - 1<<27
	for _, width := range []int{34, 56, 69, 100, 140} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 12})
		v := ansi.Strip(m.View())
		if !strings.Contains(v, "… 1023.9 GB+") {
			t.Errorf("width %d: size not shown:\n%s", width, v)
		}
		for _, l := range strings.Split(v, "\n") {
			if w := ansi.StringWidth(l); w > width {
				t.Errorf("width %d: line is %d: %q", width, w, l)
			}
		}
	}
}

func TestZIsTextInPrompts(t *testing.T) {
	m, _, started := sizesModel(t)
	for _, key := range []string{"/", "n", "f", "r", "tab", "F"} {
		if key == "tab" {
			press(m, tea.KeyTab)
		} else {
			m.Update(keys(key))
		}
		m.input.set("")
		m.Update(keys("z"))
		if m.input.String() != "z" || len(*started) != 0 {
			t.Errorf("%s: input %q", key, m.input.String())
		}
		press(m, tea.KeyEsc)
	}
}

func TestHelpMentionsSizes(t *testing.T) {
	if help := ansi.Strip(strings.Join(helpContent(100, 100), "\n")); !strings.Contains(help, "z             add up folder sizes (on/off)") {
		t.Errorf("got:\n%s", help)
	}
}
