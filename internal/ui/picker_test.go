package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/state"
)

func press(m *Model, types ...tea.KeyType) {
	for _, k := range types {
		m.Update(tea.KeyMsg{Type: k})
	}
}

func selectedName(m *Model) string {
	e, _ := m.selected()
	return e.Name
}

func TestBackAndForward(t *testing.T) {
	m, dir := newTestModel(t, 2)
	sub := filepath.Join(dir, "sub")

	m.Update(keys("-"))
	if m.CurrentPath != dir || m.message == "" {
		t.Error("going back with no history should stay put and say so")
	}

	press(m, tea.KeyRight, tea.KeyLeft) // into sub and out again
	m.Update(keys("j"))                 // select file00.txt
	press(m, tea.KeyLeft)               // up to the parent of dir

	m.Update(keys("-"))
	if m.CurrentPath != dir || selectedName(m) != "file00.txt" {
		t.Errorf("back: %s, selected %q", m.CurrentPath, selectedName(m))
	}
	m.Update(keys("-"))
	if m.CurrentPath != sub {
		t.Errorf("back twice: %s", m.CurrentPath)
	}
	m.Update(keys("+"))
	m.Update(keys("+"))
	if m.CurrentPath != filepath.Dir(dir) {
		t.Errorf("forward twice: %s", m.CurrentPath)
	}

	// Going somewhere new clears the forward history.
	m.Update(keys("-"))
	m.navigate(sub, "")
	if len(m.forward) != 0 {
		t.Error("forward history kept after going somewhere new")
	}
}

func TestBackSkipsDeletedFolders(t *testing.T) {
	m, dir := newTestModel(t, 1)
	gone, other := filepath.Join(dir, "gone"), filepath.Join(dir, "sub")
	os.Mkdir(gone, 0755)
	m.navigate(gone, "")
	m.navigate(other, "")
	os.Remove(gone)

	m.Update(keys("-"))
	if m.CurrentPath != dir || m.messageErr {
		t.Errorf("path=%s msg=%q", m.CurrentPath, m.message)
	}
	m.Update(keys("+"))
	if m.CurrentPath != other {
		t.Errorf("forward: %s", m.CurrentPath)
	}
}

func TestBookmarkAndJump(t *testing.T) {
	m, dir := newTestModel(t, 1)
	sub := filepath.Join(dir, "sub")
	m.navigate(sub, "")
	m.Update(keys("b"))
	if !strings.Contains(m.View(), "★") {
		t.Error("bookmarked folder has no star")
	}
	m.Update(keys("-"))

	press(m, tea.KeyTab)
	m.Update(keys("sub"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "★") || !strings.Contains(v, "Jump to:") {
		t.Errorf("jump list not shown:\n%s", v)
	}
	press(m, tea.KeyEnter)
	if m.CurrentPath != sub || m.mode != modeNormal {
		t.Errorf("jumped to %s, mode %d", m.CurrentPath, m.mode)
	}

	// A bookmark that has gone missing is kept until the user removes it: it
	// may just be on a disk that isn't connected.
	m.Update(keys("-"))
	os.Remove(sub)
	press(m, tea.KeyTab, tea.KeyEnter)
	if m.mode != modeJump || !m.messageErr || len(m.picker.items) != 1 {
		t.Errorf("mode=%d msg=%q items=%d", m.mode, m.message, len(m.picker.items))
	}
	press(m, tea.KeyCtrlX)
	if places, _ := m.store.Load(); len(m.picker.items) != 0 || len(places.Bookmarks) != 0 {
		t.Error("bookmark not removed")
	}
}

func TestDamagedPlacesDoNotStopTheApp(t *testing.T) {
	file := filepath.Join(t.TempDir(), "places.json")
	os.WriteFile(file, []byte("{"), 0600)
	m := NewModel(t.TempDir(), state.NewStore(file))
	if !m.messageErr {
		t.Error("no error shown")
	}
	press(m, tea.KeyTab)
	m.Update(keys("b"))
	if m.mode != modeNormal || !m.messageErr {
		t.Errorf("mode=%d msg=%q", m.mode, m.message)
	}
}

func finishFind(t *testing.T, m *Model) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !m.picker.status.Done; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("search didn't finish")
		}
		m.Update(findTickMsg{m.picker.id})
	}
}

func TestFindFileInSubfolder(t *testing.T) {
	m, dir := newTestModel(t, 3)
	deep := filepath.Join(dir, "sub", "deep")
	os.Mkdir(deep, 0755)
	os.WriteFile(filepath.Join(deep, "a.txt"), nil, 0644)
	os.WriteFile(filepath.Join(deep, "target.txt"), nil, 0644)

	m.Update(keys("F"))
	m.Update(keys("dp trgt")) // typed before any results have arrived
	finishFind(t, m)
	if !strings.Contains(ansi.Strip(m.View()), filepath.Join("sub", "deep", "target.txt")) {
		t.Error("result not shown")
	}
	press(m, tea.KeyEnter)
	if m.CurrentPath != deep || selectedName(m) != "target.txt" {
		t.Errorf("opened %s, selected %q", m.CurrentPath, selectedName(m))
	}
	m.Update(keys("-"))
	if m.CurrentPath != dir {
		t.Errorf("back went to %s", m.CurrentPath)
	}
}

func TestFindInSameFolderClearsFilter(t *testing.T) {
	m, dir := newTestModel(t, 3)
	m.filter = "file00"
	m.refreshVisible("")
	m.Update(keys("F"))
	m.Update(keys("file02"))
	finishFind(t, m)
	press(m, tea.KeyEnter)
	if m.CurrentPath != dir || m.filter != "" || selectedName(m) != "file02.txt" {
		t.Errorf("filter %q, selected %q", m.filter, selectedName(m))
	}
}

func TestClosedSearchIgnoresLateResults(t *testing.T) {
	m, _ := newTestModel(t, 3)
	m.Update(keys("F"))
	old := m.picker.id
	press(m, tea.KeyEsc)
	if m.findProgress(findTickMsg{old}) != nil {
		t.Error("a closed search keeps ticking")
	}
	press(m, tea.KeyTab)
	m.Update(findTickMsg{old})
	if len(m.picker.items) != 0 {
		t.Error("search results ended up in the jump list")
	}
}

func TestSelectionIsKeptWhileResultsArrive(t *testing.T) {
	m, dir := newTestModel(t, 0)
	m.mode = modeFind
	m.input.set("view")
	m.picker.finder = fs.StartFind(dir, false, 10) // finds "sub", which doesn't match
	for _, name := range []string{"x/preview", "x/overview"} {
		m.picker.items = append(m.picker.items, newPickItem(name, name, false))
	}
	m.filterPicker()
	press(m, tea.KeyDown)
	want, _ := m.picked()

	os.WriteFile(filepath.Join(dir, "view"), nil, 0644) // a better match
	m.picker.finder.Stop()
	m.picker.finder = fs.StartFind(dir, false, 10)
	finishFind(t, m)
	if got, _ := m.picked(); got.path != want.path || m.picker.sel != 2 {
		t.Errorf("selected %q at %d, want %q at 2", got.path, m.picker.sel, want.path)
	}
}

func TestPickerFitsTerminal(t *testing.T) {
	m, _ := newTestModel(t, 0)
	m.mode = modeFind
	m.picker.items = []pickItem{
		newPickItem("", strings.Repeat("long/", 40)+"blåbær.txt", false),
		newPickItem("", strings.Repeat("漢字/", 40)+"📁.txt", true),
		newPickItem("", "line\nbreak\x1b[31m", false),
	}
	for _, query := range []string{"", "b", "r"} {
		m.input.set(query)
		m.filterPicker()
		for _, size := range [][2]int{{100, 20}, {30, 8}, {3, 6}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			lines := m.pickerLines(size[0], m.listHeight())
			for _, l := range lines {
				if w := ansi.StringWidth(l); w > size[0] || strings.Contains(l, "\n") {
					t.Errorf("%v %q: width %d: %q", size, query, w, l)
				}
			}
		}
	}
}

func TestHelpScrolls(t *testing.T) {
	m, _ := newTestModel(t, 0)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(keys("?"))
	for i := 0; i < 50; i++ {
		press(m, tea.KeyDown)
	}
	if !strings.Contains(m.View(), "quit and stay") {
		t.Error("can't scroll to the end of the help")
	}
	press(m, tea.KeyEsc)
	if m.mode != modeNormal {
		t.Error("help didn't close")
	}
}
