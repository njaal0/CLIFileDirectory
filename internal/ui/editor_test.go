package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

// runEditor edits the current file without a terminal.
func runEditor(m *Model, editor string) {
	path := m.selectedPath()
	undoFrom := findUndo(m.undoMoves(), path)
	err := editorFor(editor, path).Run()
	m.Update(editorDoneMsg{path, err, undoFrom})
}

func TestEditorSetting(t *testing.T) {
	t.Setenv("VISUAL", " ")
	t.Setenv("EDITOR", "code --wait")
	if got := editorCommand(); got != "code --wait" {
		t.Errorf("got %q", got)
	}
	t.Setenv("VISUAL", "vim")
	if got := editorCommand(); got != "vim" {
		t.Errorf("$VISUAL should come first, got %q", got)
	}
}

func TestEditorCommandHandlesOptionsAndOddNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "my editor")
	os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s|' \"$@\"\n"), 0755)
	path := filepath.Join(dir, `a $(touch pwned) "'; b`)
	cmd := editorFor(`"`+script+`" --wait`, path)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil || string(out) != "--wait|"+path+"|" {
		t.Errorf("got %q, %v", out, err)
	}
	if there(dir, "pwned") {
		t.Error("part of a file name was run")
	}
}

func TestOnlyFilesCanBeEdited(t *testing.T) {
	t.Setenv("VISUAL", "true")
	m, dir := newTestModel(t, 1)
	if m.handle(keys("e")) != nil || m.message == "" { // on "sub"
		t.Error("opened a folder")
	}
	m.Update(keys("j"))
	if m.handle(keys("e")) == nil {
		t.Error("didn't open the file")
	}
	os.Remove(filepath.Join(dir, "file00.txt"))
	if m.handle(keys("e")) != nil || !m.messageErr {
		t.Error("opened a missing file")
	}
}

func TestEditorErrors(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	m, _ := newTestModel(t, 1)
	m.Update(keys("j"))
	t.Setenv("VISUAL", "no-such-editor-navcd")
	runEditor(m, editorCommand())
	if !m.messageErr || !strings.Contains(m.message, `can't find the editor "no-such-editor-navcd"`) {
		t.Errorf("msg %q", m.message)
	}
	m.clearMessage()
	runEditor(m, "false")
	if !strings.Contains(m.message, "the editor failed") {
		t.Errorf("msg %q", m.message)
	}
	m.clearMessage()
	runEditor(m, "true")
	if m.message != "" || selectedName(m) != "file00.txt" {
		t.Errorf("msg %q, cursor on %q", m.message, selectedName(m))
	}
}

func TestUndoWorksAfterEditorReplacesFile(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh")
	}
	replace := `f() { echo edited > "$1.new" && mv "$1.new" "$1"; }; f`
	m, dir := newTestModel(t, 1)
	m.Update(keys("j"))
	rename(m, "b.txt")
	runEditor(m, replace)
	undo(t, m)
	if got, _ := os.ReadFile(filepath.Join(dir, "file00.txt")); string(got) != "edited\n" {
		t.Errorf("not undone, msg %q", m.message)
	}

	// If it was already another file, editing it doesn't make it ours.
	rename(m, "c.txt")
	c := filepath.Join(dir, "c.txt")
	os.WriteFile(c+".other", nil, 0644)
	os.Rename(c+".other", c)
	runEditor(m, replace)
	undo(t, m)
	if !there(c) || there(dir, "file00.txt") || !m.messageErr {
		t.Errorf("moved another file, msg %q", m.message)
	}
}

func TestDeletePromptCountsContents(t *testing.T) {
	m, dir := newTestModel(t, 1)
	prompt := func() string {
		lines := strings.Split(ansi.Strip(m.View()), "\n")
		return lines[len(lines)-1]
	}
	count := func() {
		cmd := m.handle(keys("d"))
		if !strings.Contains(prompt(), "to Trash?") || strings.Contains(prompt(), "inside") {
			t.Errorf("before counting: %q", prompt())
		}
		m.Update(cmd())
	}

	count()
	if !strings.Contains(prompt(), "Move “sub” (empty) to Trash?") {
		t.Errorf("got %q", prompt())
	}
	press(m, tea.KeyEsc)

	os.MkdirAll(filepath.Join(dir, "sub", "inner"), 0755)
	os.WriteFile(filepath.Join(dir, "sub", "inner", ".hidden"), nil, 0644)
	count()
	if !strings.Contains(prompt(), "Move “sub” (2 items inside) to Trash?") {
		t.Errorf("got %q", prompt())
	}
	press(m, tea.KeyEsc)

	m.Update(keys("a"))
	count()
	if !strings.Contains(prompt(), "Move 2 items (2 items inside) to Trash?") {
		t.Errorf("got %q", prompt())
	}
	press(m, tea.KeyEsc, tea.KeyEsc)

	// A count for an earlier question isn't shown in the next one.
	old := m.handle(keys("d"))
	press(m, tea.KeyEsc)
	if msg := old().(deleteCountMsg); !msg.contents.More {
		t.Error("counting wasn't cancelled")
	}
	m.reload("file00.txt")
	cmd := m.handle(keys("d"))
	m.Update(deleteCountMsg{m.deleteCount.id - 1, fs.Contents{Items: 99}})
	m.Update(cmd())
	if p := prompt(); !strings.Contains(p, "Move “file00.txt” to Trash?") {
		t.Errorf("got %q", p)
	}
}

func TestDeletePromptKeepsKeysVisible(t *testing.T) {
	m, dir := newTestModel(t, 0)
	name := strings.Repeat("long-", 30)
	os.Mkdir(filepath.Join(dir, name), 0755)
	m.reload(name)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(keys("d"))
	m.Update(deleteCountMsg{m.deleteCount.id, fs.Contents{Folders: 1, Items: deleteCountLimit, More: true}})
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "10000+ items inside") || !strings.Contains(last, "y yes") {
		t.Errorf("got %q", last)
	}
}
