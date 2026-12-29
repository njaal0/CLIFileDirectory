package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// showPreview selects name and loads its preview, including highlighting.
func showPreview(t *testing.T, m *Model, name string) {
	t.Helper()
	m.reload(name)
	m.syncPreview()
	e, _ := m.selected()
	data := loadPreview(filepath.Join(m.CurrentPath, name), e.IsDir, m.showHidden, m.sortMode, m.reversed)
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
