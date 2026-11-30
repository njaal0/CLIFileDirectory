package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func tempTrash(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", "")
}

func undo(t *testing.T, m *Model) {
	t.Helper()
	m.Update(keys("u"))
	if m.mode != modeConfirmUndo {
		t.Fatalf("no question, msg %q", m.message)
	}
	m.Update(keys("y"))
	finishJob(t, m)
}

func rename(m *Model, to string) {
	m.Update(keys("r"))
	m.input.set(to)
	press(m, tea.KeyEnter)
}

func TestUndoTrash(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 3)
	m.Update(keys("j"))
	space(m)
	space(m)
	m.Update(keys("d"))
	m.Update(keys("y"))
	if there(dir, "file00.txt") || !strings.Contains(m.message, "u undoes") {
		t.Fatalf("not deleted, msg %q", m.message)
	}

	m.Update(keys("u"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Restore 2 items to ") || strings.Contains(v, "skip") {
		t.Errorf("question:\n%s", v)
	}
	press(m, tea.KeyEnter) // only y means yes
	if there(dir, "file00.txt") || len(m.undo) != 1 || m.job != nil {
		t.Error("undone without a yes")
	}

	undo(t, m)
	if !there(dir, "file00.txt") || !there(dir, "file01.txt") || !strings.HasPrefix(m.message, "restored 2 items") {
		t.Errorf("not restored, msg %q", m.message)
	}
	m.Update(keys("u"))
	if m.mode != modeNormal || m.message != "nothing to undo" {
		t.Errorf("mode %d, msg %q", m.mode, m.message)
	}
}

func TestUndoGoesBackStepByStep(t *testing.T) {
	m, dir := newTestModel(t, 1)
	sub := filepath.Join(dir, "sub")
	m.Update(keys("j"))
	rename(m, "renamed.txt")
	m.Update(keys("x"))
	m.navigate(sub, "")
	m.Update(keys("v"))
	finishJob(t, m)
	rename(m, "again.txt")
	rename(m, "again.txt") // the same name isn't a change
	if len(m.undo) != 3 {
		t.Fatalf("%d steps, want 3", len(m.undo))
	}

	m.Update(keys("u"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Rename “again.txt” back to “renamed.txt”?") {
		t.Errorf("question:\n%s", v)
	}
	press(m, tea.KeyEsc)
	undo(t, m)
	if selectedName(m) != "renamed.txt" {
		t.Errorf("cursor on %q", selectedName(m))
	}
	undo(t, m)
	if !there(dir, "renamed.txt") || m.CurrentPath != sub {
		t.Errorf("move not undone, or changed folder to %s", m.CurrentPath)
	}
	undo(t, m)
	if !there(dir, "file00.txt") || there(dir, "renamed.txt") {
		t.Error("first rename not undone")
	}
}

func TestUndoIgnoresCopiesAndSaysWhatItUndoes(t *testing.T) {
	m, dir := newTestModel(t, 1)
	m.Update(keys("j"))
	rename(m, "b.txt")
	m.Update(keys("c"))
	m.Update(keys("v"))
	finishJob(t, m)
	if strings.Contains(m.message, "u undoes") {
		t.Errorf("a copy can't be undone, but msg is %q", m.message)
	}
	m.Update(keys("u"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Rename “b.txt” back") {
		t.Errorf("question:\n%s", v)
	}
	m.Update(keys("y"))
	finishJob(t, m)
	if !there(dir, "b 2.txt") || !there(dir, "file00.txt") {
		t.Error("undo touched the copy, or didn't undo the rename")
	}
}

func TestFailedUndoCanBeRetriedOrSkipped(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 3)
	m.Update(keys("j"))
	rename(m, "first.txt")
	m.reload("file01.txt")
	space(m)
	space(m)
	m.Update(keys("d"))
	m.Update(keys("y"))
	inTheWay := filepath.Join(dir, "file01.txt")
	os.WriteFile(inTheWay, []byte("new"), 0644)

	undo(t, m)
	if got, _ := os.ReadFile(inTheWay); string(got) != "new" || !there(dir, "file02.txt") {
		t.Error("overwrote a file, or didn't restore the other one")
	}
	if !m.messageErr || !strings.Contains(m.message, "already exists") || len(m.undo) != 2 || len(m.undo[1].moves) != 1 {
		t.Fatalf("msg %q, steps %+v", m.message, m.undo)
	}

	undo(t, m) // still in the way
	m.Update(keys("u"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "“file01.txt”") || !strings.Contains(v, "s skip") {
		t.Errorf("question:\n%s", v)
	}
	press(m, tea.KeyEsc)
	if len(m.undo) != 2 {
		t.Fatal("cancelling removed the step")
	}

	os.Remove(inTheWay)
	undo(t, m)
	if got, _ := os.ReadFile(inTheWay); string(got) != "hello\nworld\n" || len(m.undo) != 1 {
		t.Errorf("retry failed, msg %q", m.message)
	}

	// Skipping a step makes it possible to undo the one before it.
	m.reload("file02.txt")
	m.Update(keys("d"))
	m.Update(keys("y"))
	os.WriteFile(filepath.Join(dir, "file02.txt"), nil, 0644)
	m.Update(keys("u"))
	m.Update(keys("s")) // not offered yet, so this cancels
	if len(m.undo) != 2 {
		t.Fatal("skipped a step that hasn't failed")
	}
	undo(t, m)
	m.Update(keys("u"))
	m.Update(keys("s"))
	undo(t, m)
	if !there(dir, "file00.txt") {
		t.Errorf("rename not undone, msg %q", m.message)
	}
}

func TestUndoFollowsTheCurrentFolder(t *testing.T) {
	m, dir := newTestModel(t, 0)
	os.MkdirAll(filepath.Join(dir, "sub", "inner"), 0755)
	os.Mkdir(filepath.Join(dir, "sub-other"), 0755) // only the name starts the same
	m.reload("sub")
	rename(m, "moved")
	m.navigate(filepath.Join(dir, "moved", "inner"), "")
	undo(t, m)
	if want := filepath.Join(dir, "sub", "inner"); m.CurrentPath != want || m.messageErr {
		t.Errorf("in %s, want %s, msg %q", m.CurrentPath, want, m.message)
	}
}

func TestCannotUndoWhileCopying(t *testing.T) {
	m, dir := newTestModel(t, 1)
	m.Update(keys("j"))
	rename(m, "b.txt")
	startBigCopy(t, m, dir)
	m.Update(keys("u"))
	if m.mode != modeNormal {
		t.Error("undo should wait for the copy")
	}
	press(m, tea.KeyEsc)
	finishJob(t, m)
}

func TestUndoQuestionShowsKeysOnNarrowScreens(t *testing.T) {
	m, _ := newTestModel(t, 1)
	m.Update(keys("j"))
	rename(m, strings.Repeat("long-", 20)+".txt")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(keys("u"))
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "y yes") || ansi.StringWidth(last) > 80 {
		t.Errorf("got %q", last)
	}
}
