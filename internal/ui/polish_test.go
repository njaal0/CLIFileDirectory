package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/git"
)

// showPreview selects name and loads its preview, including highlighting.
func showPreview(t *testing.T, m *Model, name string) {
	t.Helper()
	m.reload(name)
	m.syncPreview()
	e, _ := m.selected()
	data := loadPreview(filepath.Join(m.CurrentPath, name), e.IsDir, m.showHidden, m.sortMode)
	if cmd := m.previewLoaded(previewLoadedMsg{m.preview.id, data}); cmd != nil {
		m.Update(cmd())
	}
}

func TestPreviewScrolls(t *testing.T) {
	m, dir := newTestModel(t, 1)
	var text strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&text, "line-%d\n", i)
	}
	os.WriteFile(filepath.Join(dir, "long.txt"), []byte(text.String()), 0644)
	showPreview(t, m, "long.txt")

	if v := ansi.Strip(m.View()); !strings.Contains(v, "1–12 of 100") || !strings.Contains(v, "line-12 ") {
		t.Errorf("start:\n%s", v)
	}
	m.Update(keys("K"))
	if m.preview.offset != 0 {
		t.Error("scrolled past the start")
	}
	m.Update(keys("J"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "6–17 of 100") {
		t.Errorf("after J:\n%s", v)
	}
	for i := 0; i < 50; i++ {
		press(m, tea.KeyShiftDown)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "89–100 of 100") {
		t.Errorf("end:\n%s", v)
	}
	// More room means less to scroll.
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 200})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "line-1 ") {
		t.Errorf("after growing:\n%s", v)
	}
	press(m, tea.KeyUp)
	if m.preview.offset != 0 {
		t.Error("another preview starts scrolled")
	}
}

func TestFolderPreviewScrolls(t *testing.T) {
	m, dir := newTestModel(t, 0)
	for i := 0; i < 30; i++ {
		os.WriteFile(filepath.Join(dir, "sub", fmt.Sprintf("item%02d", i)), nil, 0644)
	}
	showPreview(t, m, "sub")
	for i := 0; i < 10; i++ {
		m.Update(keys("J"))
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "19–30 of 30") || !strings.Contains(v, "item29") {
		t.Errorf("got:\n%s", v)
	}
}

func TestHighlightedPreviewFits(t *testing.T) {
	old := renderer.ColorProfile()
	renderer.SetColorProfile(termenv.ANSI256)
	defer renderer.SetColorProfile(old)

	m, dir := newTestModel(t, 0)
	code := "package main // " + strings.Repeat("漢字", 400) + "\nfunc main() {}\n"
	os.WriteFile(filepath.Join(dir, "main.go"), []byte(code), 0644)
	showPreview(t, m, "main.go")
	if m.preview.data.spans == nil {
		t.Fatal("not highlighted")
	}
	if want := syntaxStyles[1].Render("x"); want == lipgloss.NewStyle().Render("x") {
		t.Fatal("the test isn't using colors")
	}
	for _, size := range [][2]int{{120, 20}, {71, 12}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for i, l := range strings.Split(m.View(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v line %d is %d wide", size, i, w)
			}
		}
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "package main") {
		t.Errorf("text missing:\n%s", v)
	}
}

func TestStaleHighlightingIsDropped(t *testing.T) {
	m, _ := newTestModel(t, 2)
	m.Update(keys("j"))
	cmd := m.previewLoaded(previewLoadedMsg{m.preview.id, preview{kind: previewText, lines: []string{"x"}}})
	old := m.preview.id
	m.Update(keys("j"))
	m.Update(previewLoadedMsg{m.preview.id, preview{kind: previewText, lines: []string{"a", "b"}}})
	if msg := cmd().(previewHighlightedMsg); msg.id != old || msg.spans != nil {
		t.Error("highlighting wasn't cancelled")
	}
	m.Update(previewHighlightedMsg{old, nil})
	m.View() // would crash if spans and lines didn't match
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

func TestGitMarkers(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't available")
	}
	m, dir := newTestModel(t, 1)
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	if m.syncGit() != nil {
		t.Error("status is read again without a reload")
	}

	press(m, tea.KeyCtrlR)
	m.git.stale = true
	msg := m.syncGit()().(gitLoadedMsg)
	m.Update(gitLoadedMsg{msg.id - 1, git.Status{}}) // an outdated result
	m.Update(msg)
	if m.git.status.Of("file00.txt") != git.Untracked {
		t.Fatal("no status")
	}
	m.Update(gitLoadedMsg{msg.id - 1, git.Status{}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "? ") || !m.git.status.Any() {
		t.Errorf("no marker:\n%s", v)
	}
	for _, size := range [][2]int{{120, 20}, {60, 15}, {20, 8}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, l := range strings.Split(m.View(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v: width %d: %q", size, w, ansi.Strip(l))
			}
		}
	}

	m.navigate(filepath.Join(dir, "sub"), "")
	if m.git.status.Any() {
		t.Error("markers from the previous folder are still showing")
	}
}
