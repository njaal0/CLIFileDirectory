package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
	"github.com/njaal0/CLIFileDirectory/internal/state"
)

func keys(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func newTestModel(t *testing.T, files int) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	for i := 0; i < files; i++ {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("file%02d.txt", i)), []byte("hello\nworld\n"), 0644)
	}
	os.Mkdir(filepath.Join(dir, "sub"), 0755)
	os.WriteFile(filepath.Join(dir, ".hidden"), nil, 0644)
	m := NewModel(dir, state.NewStore(filepath.Join(t.TempDir(), "places.json")))
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	return m, dir
}

func TestTextInputUnicodeAndSpaces(t *testing.T) {
	var in textInput
	in.set("bl")
	in.handle(keys("åbær"))
	in.handle(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	in.handle(keys("x"))
	in.handle(tea.KeyMsg{Type: tea.KeyBackspace})
	if got := in.String(); got != "blåbær " {
		t.Fatalf("got %q", got)
	}
	in.handle(tea.KeyMsg{Type: tea.KeyHome})
	in.handle(keys(">"))
	if got := in.String(); got != ">blåbær " {
		t.Fatalf("got %q", got)
	}
}

func TestDirsFirstAndHiddenToggle(t *testing.T) {
	m, _ := newTestModel(t, 3)
	if m.Entries[0].Name != "sub" {
		t.Errorf("first entry = %q, want sub", m.Entries[0].Name)
	}
	if len(m.Entries) != 4 {
		t.Errorf("visible = %d, want 4 (hidden excluded)", len(m.Entries))
	}
	m.Update(keys("."))
	if len(m.Entries) != 5 {
		t.Errorf("visible = %d, want 5 after showing hidden", len(m.Entries))
	}
}

func TestScrollKeepsSelectionVisible(t *testing.T) {
	m, _ := newTestModel(t, 60)
	h := m.listHeight()
	m.Update(keys("G"))
	if m.SelectedIdx != len(m.Entries)-1 {
		t.Fatalf("G: selected %d", m.SelectedIdx)
	}
	// Scrolling back up must not leave the selection pinned at the bottom.
	for i := 0; i < h+3; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyUp})
		if m.SelectedIdx < m.ScrollOffset || m.SelectedIdx >= m.ScrollOffset+h {
			t.Fatalf("selection %d outside viewport [%d,%d)", m.SelectedIdx, m.ScrollOffset, m.ScrollOffset+h)
		}
	}
	if m.SelectedIdx != m.ScrollOffset {
		t.Errorf("after scrolling up, selection should sit at top of viewport")
	}
}

func TestCreateRenameDelete(t *testing.T) {
	m, dir := newTestModel(t, 1)
	t.Setenv("HOME", t.TempDir()) // keep the trash inside the test

	m.Update(keys("n"))
	m.Update(keys("ny mappe"))
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if _, err := os.Stat(filepath.Join(dir, "ny mappe")); err != nil {
		t.Fatalf("folder not created: %v (msg %q)", err, m.message)
	}
	if e, _ := m.selected(); e.Name != "ny mappe" {
		t.Errorf("new folder not selected, got %q", e.Name)
	}

	m.Update(keys("r"))
	m.input.set("renamed")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if _, err := os.Stat(filepath.Join(dir, "renamed")); err != nil {
		t.Fatalf("rename failed: %v (msg %q)", err, m.message)
	}

	m.Update(keys("d"))
	m.Update(keys("y"))
	if _, err := os.Stat(filepath.Join(dir, "renamed")); !os.IsNotExist(err) {
		t.Fatalf("delete failed: %v (msg %q)", err, m.message)
	}

	// Invalid names keep the prompt open and show an error.
	m.Update(keys("n"))
	m.input.set("a/b")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != modeNewDir || !m.messageErr {
		t.Errorf("invalid name: mode=%v err=%v", m.mode, m.messageErr)
	}
}

func TestGoUpSelectsPreviousFolder(t *testing.T) {
	m, dir := newTestModel(t, 5)
	m.loadDir(filepath.Join(dir, "sub"), "", nil)
	m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if e, _ := m.selected(); m.CurrentPath != dir || e.Name != "sub" {
		t.Errorf("path=%s selected=%s", m.CurrentPath, e.Name)
	}
}

func TestUnreadableDirDoesNotCrash(t *testing.T) {
	m, dir := newTestModel(t, 1)
	locked := filepath.Join(dir, "sub")
	os.Chmod(locked, 0)
	defer os.Chmod(locked, 0755)
	m.Update(tea.KeyMsg{Type: tea.KeyRight}) // "sub" is selected first
	if m.CurrentPath != dir || !m.messageErr {
		t.Errorf("expected to stay put with an error, path=%s msg=%q", m.CurrentPath, m.message)
	}
}

func TestViewFitsTerminal(t *testing.T) {
	m, _ := newTestModel(t, 40)
	for _, size := range [][2]int{{120, 30}, {80, 24}, {60, 15}, {30, 8}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, mode := range []mode{modeNormal, modeHelp, modeSearch, modeJump, modeFind, modeFindText} {
			m.mode = mode
			lines := strings.Split(m.View(), "\n")
			if len(lines) != size[1] {
				t.Errorf("%dx%d mode %d: %d lines", size[0], size[1], mode, len(lines))
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("%dx%d mode %d line %d: width %d: %q", size[0], size[1], mode, i, w, ansi.Strip(l))
				}
			}
		}
	}
}

func TestSettingsAreRemembered(t *testing.T) {
	m, dir := newTestModel(t, 1)
	m.Update(keys("."))
	m.Update(keys("s"))
	again := NewModel(dir, m.store)
	if !again.showHidden || again.sortMode != fs.SortModified {
		t.Errorf("hidden %v, sort %s", again.showHidden, again.sortMode)
	}

	// Showing hidden files just to reveal a new one isn't a preference.
	m.Update(keys("."))
	m.reveal(".hidden")
	m.Update(keys("s"))
	if again = NewModel(dir, m.store); again.showHidden || again.sortMode != fs.SortSize {
		t.Errorf("hidden %v, sort %s", again.showHidden, again.sortMode)
	}
}

func TestPastedNames(t *testing.T) {
	m, dir := newTestModel(t, 0)
	paste := func(text string) {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	}

	// A line break around what's pasted is dropped.
	m.Update(keys("f"))
	paste("\nnotes.txt\r\n")
	press(m, tea.KeyEnter)
	if !there(dir, "notes.txt") || m.mode != modeNormal {
		t.Errorf("not created, msg %q", m.message)
	}

	// One inside it is refused, and the prompt stays open to fix it.
	m.Update(keys("f"))
	paste("two\nlines")
	press(m, tea.KeyEnter)
	if m.mode != modeNewFile || !m.messageErr || !strings.Contains(m.message, "line breaks") {
		t.Errorf("mode %d, msg %q", m.mode, m.message)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 { // .hidden, notes.txt, sub
		t.Errorf("%d entries", len(entries))
	}

	// Renaming has the same rule.
	press(m, tea.KeyEsc)
	m.reload("notes.txt")
	m.Update(keys("r"))
	m.input.set("")
	paste("a\nb")
	press(m, tea.KeyEnter)
	if !there(dir, "notes.txt") || m.mode != modeRename {
		t.Errorf("renamed, msg %q", m.message)
	}

	// Typed text is never changed.
	var in textInput
	in.handle(keys("a\n"))
	if in.String() != "a\n" {
		t.Errorf("got %q", in.String())
	}
}

func TestNamesCannotBreakTheScreen(t *testing.T) {
	m, dir := newTestModel(t, 0)
	odd := []string{"two\nlines", "tab\there", "esc\x1b]52;c;cGFzdGVk\x07\x1b[31m"}
	for _, name := range odd {
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644)
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	for _, name := range odd {
		m.reload(name)
		m.mode, m.deleting = modeNormal, []string{name}
		m.setInfo("renamed a → " + name)
		m.filter = name
		for _, mode := range []mode{modeNormal, modeConfirmDelete, modeRename, modeSearch} {
			m.mode = mode
			m.input.set(name)
			view := m.View()
			if lines := strings.Split(view, "\n"); len(lines) != 12 {
				t.Errorf("%q in mode %d: %d lines, want 12", name, mode, len(lines))
			}
			if strings.Contains(view, "\x1b]52") || strings.Contains(view, "\t") || strings.Contains(view, "\x07") {
				t.Errorf("%q in mode %d: control characters reach the terminal", name, mode)
			}
		}
		m.filter = ""
	}
}

// Macs can store å as an a followed by a ring.
func TestSearchFindsDecomposedNames(t *testing.T) {
	m, dir := newTestModel(t, 1)
	name := "Bla\u030aba\u0308r.txt"
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
		t.Fatal(err)
	}
	m.reload("")
	for _, query := range []string{"blå", "bla\u030a"} {
		m.Update(keys("/"))
		m.Update(keys(query))
		if len(m.Entries) != 1 || m.Entries[0].Name != name {
			t.Errorf("filter %q: got %v", query, m.Entries)
		}
		if !strings.Contains(paths.Compose(ansi.Strip(m.View())), "Blåbär.txt") {
			t.Errorf("filter %q: the name isn't shown", query)
		}
		press(m, tea.KeyEsc)

		m.mode = modeFind
		m.input.set(query)
		m.picker = picker{items: []pickItem{newPickItem(filepath.Join(dir, name), name, false)}}
		m.filterPicker()
		if item, ok := m.picked(); !ok || item.path != filepath.Join(dir, name) {
			t.Errorf("find %q: got %+v", query, item)
		}
		m.closePicker()
	}
}

func TestReverseSorting(t *testing.T) {
	m, dir := newTestModel(t, 2)
	os.WriteFile(filepath.Join(dir, "file00.txt"), []byte("the largest"+strings.Repeat("!", 100)), 0644)
	os.Mkdir(filepath.Join(dir, "another"), 0755)
	for _, name := range []string{"a", "b", "inner/"} {
		if path := filepath.Join(dir, "sub", name); strings.HasSuffix(name, "/") {
			os.Mkdir(path, 0755)
		} else {
			os.WriteFile(path, nil, 0644)
		}
	}
	m.reload("file01.txt")
	check := func(key, order, badge, message string) {
		t.Helper()
		m.Update(keys(key))
		got := ""
		for _, e := range m.Entries {
			got += e.Name + " "
		}
		if got != order || m.message != message || selectedName(m) != "file01.txt" {
			t.Errorf("%s: got %s, cursor on %q, msg %q", key, got, selectedName(m), m.message)
		}
		if v := ansi.Strip(m.viewHeader(200)); !strings.Contains(v, " "+badge+" ") {
			t.Errorf("%s: %q not in %q", key, badge, v)
		}
	}
	check("S", "sub another file01.txt file00.txt ", "sort: name ↓", "sorted by name, reversed")

	names := ""
	for _, e := range loadPreview(filepath.Join(dir, "sub"), true, false, m.sortMode, m.reversed).entries {
		names += e.Name + " "
	}
	if names != "inner b a " {
		t.Errorf("preview has %s", names)
	}

	m.Update(keys("s")) // keeps the direction
	if v := ansi.Strip(m.viewHeader(200)); !m.reversed || !strings.Contains(v, "sort: modified ↑") {
		t.Errorf("header %q", v)
	}
	check("s", "sub another file01.txt file00.txt ", "sort: size ↑", "sorted by size, reversed")
	if again := NewModel(dir, m.store); !again.reversed || again.sortMode != fs.SortSize || again.Entries[0].Name != "sub" {
		t.Errorf("not remembered: %v, %s", again.reversed, again.sortMode)
	}
	check("S", "another sub file00.txt file01.txt ", "sort: size", "sorted by size")
	if again := NewModel(dir, m.store); again.reversed {
		t.Error("still reversed in the next run")
	}
}

func TestReversingUpdatesTheFolderPreview(t *testing.T) {
	m, _ := newTestModel(t, 1)
	m.syncPreview()
	id := m.preview.id
	m.handle(keys("S"))
	if m.syncPreview() == nil || m.preview.id == id {
		t.Error("preview not loaded again")
	}
}

func TestCapitalSIsTextInPrompts(t *testing.T) {
	m, _ := newTestModel(t, 1)
	for _, key := range []string{"/", "n", "f", "r", "tab", "F"} {
		if key == "tab" {
			press(m, tea.KeyTab)
		} else {
			m.Update(keys(key))
		}
		m.input.set("")
		m.Update(keys("S"))
		if m.input.String() != "S" || m.reversed {
			t.Errorf("%s: input %q, reversed %v", key, m.input.String(), m.reversed)
		}
		press(m, tea.KeyEsc)
	}
}

func TestHelpMentionsReversing(t *testing.T) {
	if help := ansi.Strip(strings.Join(helpContent(100, 100), "\n")); !strings.Contains(help, "S             reverse the sort order") {
		t.Errorf("got:\n%s", help)
	}
}
