package ui

import (
	"errors"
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

// Tests expect folders to be loaded right away, also on a busy computer.
func TestMain(m *testing.M) {
	loadPatience = time.Minute
	os.Exit(m.Run())
}

// slowDisk makes folders load only when the returned function is called.
func slowDisk(t *testing.T) (respond func()) {
	t.Helper()
	oldList, oldPatience := listEntries, loadPatience
	gate := make(chan struct{})
	open := false
	respond = func() {
		if !open {
			open = true
			close(gate)
		}
	}
	listEntries = func(path string) ([]fs.Entry, error) {
		<-gate
		return oldList(path)
	}
	loadPatience = time.Millisecond
	t.Cleanup(func() {
		respond()
		listEntries, loadPatience = oldList, oldPatience
	})
	return respond
}

// await starts waiting for the current load, like Update does, and returns a
// function that delivers the result.
func await(t *testing.T, m *Model) (deliver func()) {
	t.Helper()
	cmd := m.syncLoad()
	if cmd == nil {
		t.Fatal("nothing is loading")
	}
	return func() { m.Update(cmd()) }
}

func TestSlowFolderDoesNotFreezeTheApp(t *testing.T) {
	m, dir := newTestModel(t, 2)
	sub := filepath.Join(dir, "sub")
	os.WriteFile(filepath.Join(sub, "inside.txt"), nil, 0644)
	respond := slowDisk(t)

	m.handle(tea.KeyMsg{Type: tea.KeyRight})
	deliver := await(t, m)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "loading ") || !strings.Contains(v, "file00.txt") {
		t.Errorf("not shown as loading:\n%s", v)
	}
	// These could be meant for the new folder.
	for _, key := range []string{"d", "q", "j", "r"} {
		m.Update(keys(key))
	}
	if m.mode != modeNormal || m.ShouldPrintPath || selectedName(m) != "sub" || m.CurrentPath != dir {
		t.Error("a key was used on the old folder")
	}

	respond()
	deliver()
	if m.CurrentPath != sub || selectedName(m) != "inside.txt" || len(m.back) != 1 || m.loading != nil {
		t.Errorf("in %s, selected %q, %d back", m.CurrentPath, selectedName(m), len(m.back))
	}
}

func TestSlowLoadCanBeStopped(t *testing.T) {
	m, dir := newTestModel(t, 1)
	sub := filepath.Join(dir, "sub")
	m.navigate(sub, "")
	m.Update(keys("-"))
	respond := slowDisk(t)

	m.handle(keys("+"))
	deliver := await(t, m)
	press(m, tea.KeyEsc)
	respond()
	deliver() // too late
	if m.CurrentPath != dir || m.loading != nil || len(m.forward) != 1 || len(m.back) != 0 {
		t.Errorf("in %s, back %v, forward %v", m.CurrentPath, m.back, m.forward)
	}
	m.Update(keys("+"))
	if m.loading != nil {
		await(t, m)
	}
}

func TestCtrlCQuitsDuringSlowLoad(t *testing.T) {
	m, _ := newTestModel(t, 1)
	slowDisk(t)
	m.handle(tea.KeyMsg{Type: tea.KeyRight})
	if cmd := m.handle(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd == nil {
		t.Error("didn't quit")
	}
}

func TestSlowFirstFolder(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), nil, 0644)
	respond := slowDisk(t)
	m := NewModel(dir, state.NewStore(filepath.Join(t.TempDir(), "places.json")))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "  loading…") || strings.Contains(v, "empty folder") {
		t.Errorf("not shown as loading:\n%s", v)
	}
	deliver := await(t, m)
	respond()
	deliver()
	if selectedName(m) != "a.txt" {
		t.Errorf("selected %q", selectedName(m))
	}
}

func TestSlowJumpKeepsTheListUntilItArrives(t *testing.T) {
	m, dir := newTestModel(t, 1)
	sub := filepath.Join(dir, "sub")
	m.navigate(sub, "")
	m.Update(keys("b"))
	m.Update(keys("-"))
	press(m, tea.KeyTab)
	respond := slowDisk(t)
	m.handle(tea.KeyMsg{Type: tea.KeyEnter})
	deliver := await(t, m)
	if m.mode != modeJump {
		t.Error("list closed too soon")
	}
	respond()
	deliver()
	if m.mode != modeNormal || m.CurrentPath != sub {
		t.Errorf("mode %d, in %s", m.mode, m.CurrentPath)
	}
}

func TestCopyFinishingDoesNotStopSlowLoad(t *testing.T) {
	m, dir := newTestModel(t, 1)
	m.Update(keys("j"))
	m.Update(keys("c"))
	m.Update(keys("v"))
	for !m.job.transfer.Status().Done {
		time.Sleep(time.Millisecond)
	}
	respond := slowDisk(t)
	m.navigate(filepath.Join(dir, "sub"), "")
	deliver := await(t, m)
	if m.handle(transferTickMsg{}) == nil || m.job == nil {
		t.Error("the copy should wait for the folder")
	}
	respond()
	deliver()
	if m.CurrentPath != filepath.Join(dir, "sub") {
		t.Errorf("in %s", m.CurrentPath)
	}
	loadPatience = time.Minute
	finishJob(t, m)
	if !strings.HasPrefix(m.message, "copied ") {
		t.Errorf("msg %q", m.message)
	}
}

// refocus returns the command that refreshes after coming back to the app.
func refocus(m *Model) tea.Cmd {
	m.handle(tea.FocusMsg{})
	return m.syncRefresh()
}

func TestFocusRefreshesAndKeepsTheView(t *testing.T) {
	m, dir := newTestModel(t, 60)
	m.Update(keys("G"))
	for i := 0; i < 5; i++ {
		m.Update(keys("k"))
	}
	name, offset, preview := selectedName(m), m.ScrollOffset, m.preview.id
	space(m)
	m.Update(keys("k"))
	m.setInfo("still here")
	preview = m.preview.id

	m.Update(refocus(m)()) // nothing has changed
	if m.preview.id != preview {
		t.Error("preview was loaded again")
	}

	os.WriteFile(filepath.Join(dir, "zzz.txt"), nil, 0644)
	m.Update(refocus(m)())
	if m.indexOf("zzz.txt") < 0 {
		t.Error("new file not shown")
	}
	if selectedName(m) != name || m.ScrollOffset != offset || !m.marks[name] || m.preview.id != preview || m.message != "still here" {
		t.Errorf("view changed: %q, offset %d, marks %v, msg %q", selectedName(m), m.ScrollOffset, m.marks, m.message)
	}

	idx := m.SelectedIdx
	os.Remove(filepath.Join(dir, name))
	m.Update(refocus(m)())
	if m.SelectedIdx != idx || selectedName(m) == name || len(m.marks) != 0 || m.preview.id == preview {
		t.Errorf("after deleting: %q at %d, marks %v", selectedName(m), m.SelectedIdx, m.marks)
	}
}

func TestRefreshWaitsForPrompts(t *testing.T) {
	m, dir := newTestModel(t, 2)
	m.Update(keys("j"))
	started := refocus(m)
	m.Update(keys("r"))
	os.Remove(filepath.Join(dir, "file00.txt"))
	m.handle(started())
	if selectedName(m) != "file00.txt" {
		t.Fatal("the item being renamed was replaced by another")
	}
	if refocus(m) != nil {
		t.Error("refreshed during a prompt")
	}
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	cmd := m.syncRefresh()
	if cmd == nil {
		t.Fatal("not refreshed after the prompt")
	}
	m.Update(cmd())
	if m.indexOf("file00.txt") >= 0 {
		t.Error("deleted file still shown")
	}
}

func TestOutdatedRefreshIsDropped(t *testing.T) {
	m, dir := newTestModel(t, 1)
	old := refocus(m)()
	if refocus(m) != nil {
		t.Error("started another refresh before the first was done")
	}
	os.WriteFile(filepath.Join(dir, "new.txt"), nil, 0644)
	m.reload("")
	m.handle(old)
	if m.indexOf("new.txt") < 0 {
		t.Error("an outdated list replaced a newer one")
	}
	cmd := m.syncRefresh()
	if cmd == nil {
		t.Fatal("the refresh asked for in the meantime was forgotten")
	}
	m.navigate(filepath.Join(dir, "sub"), "")
	m.Update(cmd())
	if len(m.all) != 0 {
		t.Error("got the contents of another folder")
	}
}

func TestStoppedReloadContinuesInBackground(t *testing.T) {
	m, dir := newTestModel(t, 1)
	os.WriteFile(filepath.Join(dir, "new.txt"), nil, 0644)
	respond := slowDisk(t)
	m.handle(keyCtrlR)
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	cmd := m.syncRefresh()
	if cmd == nil {
		t.Fatal("gave up")
	}
	m.Update(keys("j"))
	if selectedName(m) != "file00.txt" {
		t.Error("keys don't work during a refresh")
	}
	respond()
	m.Update(cmd())
	if m.indexOf("new.txt") < 0 || selectedName(m) != "file00.txt" {
		t.Errorf("selected %q in %v", selectedName(m), m.Entries)
	}
}

var keyCtrlR = tea.KeyMsg{Type: tea.KeyCtrlR}

func TestRefreshErrorIsShown(t *testing.T) {
	m, _ := newTestModel(t, 1)
	listed := len(m.all)
	m.handle(dirRefreshedMsg{m.loadID, m.CurrentPath, dirResult{err: errors.New("gone")}})
	if !m.messageErr || len(m.all) != listed {
		t.Errorf("msg %q, %d entries", m.message, len(m.all))
	}
}
