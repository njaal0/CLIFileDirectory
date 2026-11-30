package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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
	m.loadDir(filepath.Join(dir, "sub"), "")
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
		for _, mode := range []mode{modeNormal, modeHelp, modeSearch, modeJump, modeFind} {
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

func TestPreviewLoadsInBackgroundAndDropsStaleResults(t *testing.T) {
	m, _ := newTestModel(t, 2) // sub, file00.txt, file01.txt
	m.Update(keys("j"))
	first := m.preview.id
	if m.preview.data.kind != previewNone {
		t.Fatal("preview was read during Update instead of in the background")
	}
	m.View()
	if m.preview.data.kind != previewNone {
		t.Fatal("preview was read while drawing")
	}

	m.Update(keys("j")) // move on before the first load finishes
	second := m.preview.id

	m.Update(previewSlowMsg{first})
	m.Update(previewLoadedMsg{first, preview{kind: previewText, lines: []string{"stale"}}})
	if m.preview.data.kind != previewNone || m.preview.slow {
		t.Error("a stale message changed the current preview")
	}

	m.Update(previewSlowMsg{second})
	if !strings.Contains(m.View(), "loading…") {
		t.Error("slow load doesn't show loading…")
	}
	m.Update(previewLoadedMsg{second, preview{kind: previewText, lines: []string{"fresh"}}})
	if v := m.View(); !strings.Contains(v, "fresh") || strings.Contains(v, "loading…") {
		t.Error("loaded preview not shown")
	}
	if m.syncPreview() != nil {
		t.Error("an already loaded preview was requested again")
	}
}

func TestPreviewReloadsWhenSettingsChangeOrPaneAppears(t *testing.T) {
	m, _ := newTestModel(t, 1)
	before := m.preview.id
	m.Update(keys("."))
	if m.preview.id == before || m.preview.path == "" {
		t.Error("toggling hidden files didn't reload the preview")
	}

	m.Update(tea.WindowSizeMsg{Width: 40, Height: 20})
	if m.preview.path != "" {
		t.Error("preview still active in a narrow terminal")
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	if m.preview.path == "" {
		t.Error("preview not loaded after widening the terminal")
	}
}
