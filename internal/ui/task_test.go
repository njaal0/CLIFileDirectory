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
)

var keyCtrlC = tea.KeyMsg{Type: tea.KeyCtrlC}

// slowly replaces a function that uses the disk with one that only starts its
// work when respond is called. Folders still load right away after that.
func slowly[F any](t *testing.T, function *F, wrap func(real F, wait func()) F) (respond func()) {
	t.Helper()
	old, oldPatience := *function, loadPatience
	gate := make(chan struct{})
	open := false
	respond = func() {
		if !open {
			open = true
			loadPatience = oldPatience
			close(gate)
		}
	}
	*function = wrap(old, func() { <-gate })
	loadPatience = time.Millisecond
	t.Cleanup(func() {
		respond()
		*function = old
	})
	return respond
}

func slowCreate(create func(string) error, wait func()) func(string) error {
	return func(path string) error {
		wait()
		return create(path)
	}
}

func slowRename(rename func(string, string) error, wait func()) func(string, string) error {
	return func(from, to string) error {
		wait()
		return rename(from, to)
	}
}

func slowStat(stat func(string) (os.FileInfo, error), wait func()) func(string) (os.FileInfo, error) {
	return func(path string) (os.FileInfo, error) {
		wait()
		return stat(path)
	}
}

// startSlow presses key, which should start a task that has to be waited for.
func startSlow(t *testing.T, m *Model, key tea.KeyMsg, status string) tea.Cmd {
	t.Helper()
	cmd := m.handle(key)
	if cmd == nil || m.task == nil {
		t.Fatalf("not waiting, msg %q", m.message)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, status) {
		t.Errorf("%q not shown:\n%s", status, v)
	}
	return cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestSlowCreate(t *testing.T) {
	m, dir := newTestModel(t, 1)
	respond := slowly(t, &createDir, slowCreate)
	m.Update(keys("n"))
	m.input.set("new")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "creating folder new…")
	for _, key := range []tea.KeyMsg{keys("x"), {Type: tea.KeyEnter}, keys("q")} {
		if m.handle(key) != nil {
			t.Errorf("%s did something", key)
		}
	}
	if m.input.String() != "new" || m.ShouldPrintPath {
		t.Error("a key was used while waiting")
	}

	respond()
	m.Update(cmd())
	if !there(dir, "new") || selectedName(m) != "new" || m.mode != modeNormal || m.message != "created folder new" || m.task != nil {
		t.Errorf("selected %q, mode %d, msg %q", selectedName(m), m.mode, m.message)
	}
}

func TestSlowCreateThatFailsKeepsThePrompt(t *testing.T) {
	m, _ := newTestModel(t, 1)
	respond := slowly(t, &createFile, slowCreate)
	m.Update(keys("f"))
	m.input.set("file00.txt")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "creating file file00.txt…")
	respond()
	m.Update(cmd())
	if m.mode != modeNewFile || !m.messageErr || m.input.String() != "file00.txt" {
		t.Errorf("mode %d, msg %q", m.mode, m.message)
	}
}

func TestCtrlCQuitsDuringSlowCreate(t *testing.T) {
	m, _ := newTestModel(t, 1)
	respond := slowly(t, &createDir, slowCreate)
	m.Update(keys("n"))
	m.input.set("new")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "creating")
	if !isQuit(m.handle(keyCtrlC)) {
		t.Error("didn't quit")
	}
	respond()
	cmd() // so it isn't still creating while the folder is removed
}

func TestSlowRename(t *testing.T) {
	m, dir := newTestModel(t, 1)
	m.Update(keys("j"))
	space(m)
	m.Update(keys("k"))
	m.reload("file00.txt")
	respond := slowly(t, &renameEntry, slowRename)
	m.Update(keys("r"))
	m.input.set("b.txt")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "renaming file00.txt…")
	respond()
	m.Update(cmd())
	if !there(dir, "b.txt") || selectedName(m) != "b.txt" || !m.marks["b.txt"] || len(m.undo) != 1 {
		t.Errorf("selected %q, marks %v, %d steps, msg %q", selectedName(m), m.marks, len(m.undo), m.message)
	}
}

// A rename can't be stopped, so it must be possible to undo it even if the
// user didn't wait for it.
func TestLeavingASlowRename(t *testing.T) {
	m, dir := newTestModel(t, 2)
	sub := filepath.Join(dir, "sub")
	m.reload("file01.txt")
	rename(m, "first.txt")
	m.reload("file00.txt")
	respond := slowly(t, &renameEntry, slowRename)
	m.Update(keys("r"))
	m.input.set("b.txt")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "esc stops waiting")
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeNormal || !strings.HasPrefix(m.message, "still renaming") {
		t.Errorf("mode %d, msg %q", m.mode, m.message)
	}
	m.navigate(sub, "")

	// The newest step isn't known yet, so it can't be undone.
	for _, key := range []string{"u", "r", "e"} {
		m.clearMessage()
		if m.handle(keys(key)) != nil || m.mode != modeNormal || m.message != "still renaming file00.txt in the background" {
			t.Errorf("%s should wait, mode %d, msg %q", key, m.mode, m.message)
		}
	}
	if !isQuit(m.handle(keyCtrlC)) || !isQuit(m.handle(keys("q"))) {
		t.Error("can't quit")
	}
	m.ShouldPrintPath = false

	respond()
	m.handle(cmd())
	if m.CurrentPath != sub || m.message != "renamed file00.txt → b.txt" || len(m.undo) != 2 || len(m.left) != 0 {
		t.Errorf("in %s, %d steps, msg %q", m.CurrentPath, len(m.undo), m.message)
	}
	undo(t, m)
	if !there(dir, "file00.txt") || there(dir, "b.txt") {
		t.Errorf("not undone, msg %q", m.message)
	}
}

func TestLeftRenameShowsUpInTheList(t *testing.T) {
	m, _ := newTestModel(t, 2)
	m.reload("file01.txt")
	respond := slowly(t, &renameEntry, slowRename)
	m.Update(keys("r"))
	m.input.set("b.txt")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "renaming")
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	m.reload("sub")
	respond()
	m.handle(cmd())
	refresh := m.syncRefresh()
	if refresh == nil {
		t.Fatal("not refreshed")
	}
	m.handle(refresh())
	if m.indexOf("b.txt") < 0 || m.indexOf("file01.txt") >= 0 || selectedName(m) != "sub" {
		t.Errorf("selected %q in %v", selectedName(m), m.Entries)
	}
}

func TestSlowEditorOpen(t *testing.T) {
	t.Setenv("VISUAL", "true")
	m, _ := newTestModel(t, 2)
	m.Update(keys("j"))
	respond := slowly(t, &statFile, slowStat)
	left := startSlow(t, m, keys("e"), "opening file00.txt…")
	m.Update(keys("j"))
	if selectedName(m) != "file00.txt" {
		t.Error("a key was used while waiting")
	}
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	waited := startSlow(t, m, keys("e"), "opening file00.txt…")

	respond()
	if len(m.left) != 0 {
		t.Error("undo waits for something that changes nothing")
	}
	if m.handle(left()) != nil || m.task == nil {
		t.Error("opened the editor after the user stopped it")
	}
	if m.handle(waited()) == nil || m.task != nil {
		t.Errorf("didn't open the editor, msg %q", m.message)
	}
}

// slowTrash makes each item wait until next is called. finish lets the rest
// through.
func slowTrash(t *testing.T, m *Model) (next func(), finish func()) {
	t.Helper()
	old, oldPatience := moveToTrash, loadPatience
	steps := make(chan struct{})
	open := false
	finish = func() {
		if !open {
			open = true
			close(steps)
		}
	}
	moveToTrash = func(path string) (fs.Moved, error) {
		<-steps
		return old(path)
	}
	loadPatience = time.Millisecond
	t.Cleanup(func() {
		finish()
		moveToTrash, loadPatience = old, oldPatience
	})
	next = func() {
		t.Helper()
		loadPatience = oldPatience // folders load right away
		want := len(m.job.transfer.Status().Results) + 1
		steps <- struct{}{}
		for deadline := time.Now().Add(10 * time.Second); len(m.job.transfer.Status().Results) < want; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("item wasn't deleted")
			}
		}
	}
	return next, finish
}

// startSlowDelete deletes all the files file00.txt, file01.txt and so on.
func startSlowDelete(t *testing.T, m *Model) {
	t.Helper()
	m.reload("file00.txt")
	m.Update(keys("a"))
	delete(m.marks, "sub")
	m.Update(keys("d"))
	if cmd := m.handle(keys("y")); cmd == nil || m.job == nil {
		t.Fatalf("not deleting in the background, msg %q", m.message)
	}
}

func TestSlowDelete(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 3)
	sub := filepath.Join(dir, "sub")
	for _, name := range []string{"file01.txt", "file02.txt"} {
		os.WriteFile(filepath.Join(sub, name), nil, 0644)
	}
	next, finish := slowTrash(t, m)
	startSlowDelete(t, m)
	next()
	m.handle(transferTickMsg{})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "deleting 2/3 · file01.txt") || !strings.Contains(v, "esc stop") {
		t.Errorf("progress not shown:\n%s", v)
	}
	for _, key := range []string{"q", "d", "r", "v", "u", "c", "x", "e"} {
		if m.handle(keys(key)) != nil || m.mode != modeNormal || m.ShouldPrintPath || len(m.clipboard.paths) > 0 {
			t.Errorf("%s should wait", key)
		}
	}

	// Going to a folder with files of the same names doesn't change what's
	// deleted.
	m.navigate(sub, "")
	finish()
	finishJob(t, m)
	if there(dir, "file01.txt") || there(dir, "file02.txt") || !there(sub, "file01.txt") || !there(sub, "file02.txt") {
		t.Error("wrong files deleted")
	}
	if m.CurrentPath != sub || !strings.HasPrefix(m.message, "moved 3 items to Trash · u undoes") {
		t.Errorf("in %s, msg %q", m.CurrentPath, m.message)
	}
}

func TestCursorStaysAfterSlowDelete(t *testing.T) {
	tempTrash(t)
	m, _ := newTestModel(t, 4)
	m.reload("file01.txt")
	_, finish := slowTrash(t, m)
	m.Update(keys("d"))
	m.handle(keys("y"))
	loadPatience = time.Minute
	finish()
	finishJob(t, m)
	if m.SelectedIdx != 2 || selectedName(m) != "file02.txt" {
		t.Errorf("cursor on %q at %d", selectedName(m), m.SelectedIdx)
	}
}

func TestCursorStaysOnTheUsersItemAfterSlowDelete(t *testing.T) {
	tempTrash(t)
	m, _ := newTestModel(t, 5)
	m.reload("file01.txt")
	_, finish := slowTrash(t, m)
	m.Update(keys("d"))
	m.handle(keys("y"))
	m.Update(keys("j"))
	m.Update(keys("j")) // to file03.txt, which moves up a row when file01.txt goes
	loadPatience = time.Minute
	finish()
	finishJob(t, m)
	if selectedName(m) != "file03.txt" || m.indexOf("file01.txt") >= 0 {
		t.Errorf("cursor on %q at %d", selectedName(m), m.SelectedIdx)
	}
}

// Finishing a delete reads the folder again, which mustn't disturb a prompt
// that was opened while it was running.
func TestSlowDeleteFinishingUnderAPrompt(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 3)
	m.reload("file00.txt")
	_, finish := slowTrash(t, m)
	m.Update(keys("d"))
	m.handle(keys("y"))
	m.Update(keys("n"))
	m.input.set("new")
	loadPatience = time.Minute
	finish()
	finishJob(t, m)
	if m.mode != modeNewDir || m.input.String() != "new" || m.indexOf("file00.txt") >= 0 {
		t.Fatalf("mode %d, input %q, msg %q", m.mode, m.input.String(), m.message)
	}
	press(m, tea.KeyEnter)
	if !there(dir, "new") || selectedName(m) != "new" {
		t.Errorf("selected %q, msg %q", selectedName(m), m.message)
	}
}

// Both read the folder again when they finish, so the delete waits for the
// task, and neither outcome is lost.
func TestSlowDeleteWaitsForASlowCreate(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 2)
	m.reload("file00.txt")
	_, finish := slowTrash(t, m)
	m.Update(keys("d"))
	m.handle(keys("y"))
	respond := slowly(t, &createDir, slowCreate)
	m.Update(keys("n"))
	m.input.set("new")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "creating folder new…")

	finish()
	<-m.job.transfer.(*trashing).done
	if m.handle(transferTickMsg{}) == nil || m.job == nil || m.task == nil {
		t.Fatalf("didn't wait for the create, msg %q", m.message)
	}
	respond()
	m.Update(cmd())
	finishJob(t, m)
	if !there(dir, "new") || selectedName(m) != "new" || m.indexOf("file00.txt") >= 0 || len(m.undo) != 1 {
		t.Errorf("selected %q, %d steps, msg %q", selectedName(m), len(m.undo), m.message)
	}
}

func TestStoppedDeleteCanBeUndone(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 4)
	next, finish := slowTrash(t, m)
	startSlowDelete(t, m)
	os.Remove(filepath.Join(dir, "file01.txt")) // makes this one fail
	next()
	next()
	press(m, tea.KeyEsc)
	finish() // the third was already being deleted
	finishJob(t, m)
	if there(dir, "file00.txt") || there(dir, "file02.txt") || !there(dir, "file03.txt") {
		t.Error("didn't stop before the fourth file")
	}
	if !m.messageErr || !strings.Contains(m.message, "1 failed (file01.txt") ||
		!strings.Contains(m.message, "stopped · moved 2 items to Trash · u undoes") {
		t.Errorf("msg %q", m.message)
	}
	undo(t, m)
	if !there(dir, "file00.txt") || !there(dir, "file02.txt") {
		t.Errorf("not restored, msg %q", m.message)
	}
}

func TestCtrlCDuringDeleteFinishesTheItemFirst(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 3)
	_, finish := slowTrash(t, m)
	startSlowDelete(t, m)
	if m.handle(keyCtrlC) != nil {
		t.Fatal("quit in the middle of an item")
	}
	finish()
	<-m.job.transfer.(*trashing).done
	if !isQuit(m.handle(transferTickMsg{})) || m.ShouldPrintPath {
		t.Error("didn't quit afterwards")
	}
	if there(dir, "file00.txt") || !there(dir, "file01.txt") {
		t.Error("should delete only the first file")
	}
}

func TestSecondCtrlCDuringDeleteQuitsRightAway(t *testing.T) {
	tempTrash(t)
	m, _ := newTestModel(t, 2)
	_, finish := slowTrash(t, m)
	startSlowDelete(t, m)
	m.handle(keyCtrlC)
	if !isQuit(m.handle(keyCtrlC)) {
		t.Error("second ctrl+c should quit")
	}
	finish()
	<-m.job.transfer.(*trashing).done
}

func TestSlowErrorAfterLeavingIsShown(t *testing.T) {
	m, _ := newTestModel(t, 1)
	respond := slowly(t, &createDir, func(_ func(string) error, wait func()) func(string) error {
		return func(string) error {
			wait()
			return errors.New("disk is gone")
		}
	})
	m.Update(keys("n"))
	m.input.set("new")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "creating")
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	respond()
	m.handle(cmd())
	if !m.messageErr || m.message != "disk is gone" || m.mode != modeNormal {
		t.Errorf("mode %d, msg %q", m.mode, m.message)
	}
}

// leaveRename starts renaming the current item to name on a slow disk, and
// stops waiting for it. finish lets it finish.
func leaveRename(t *testing.T, m *Model, name string) (finish func()) {
	t.Helper()
	respond := slowly(t, &renameEntry, slowRename)
	m.Update(keys("r"))
	m.input.set(name)
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "renaming")
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	loadPatience = time.Minute
	return func() {
		respond()
		m.Update(cmd())
	}
}

func TestLeftRenameThatFailsAllowsUndoAgain(t *testing.T) {
	m, dir := newTestModel(t, 2)
	m.reload("file01.txt")
	rename(m, "first.txt")
	m.reload("file00.txt")
	finish := leaveRename(t, m, "first.txt") // taken
	finish()
	if !m.messageErr || len(m.left) != 0 {
		t.Errorf("%d left, msg %q", len(m.left), m.message)
	}
	undo(t, m)
	if !there(dir, "file01.txt") {
		t.Errorf("not undone, msg %q", m.message)
	}
}

func TestUndoWaitsForALeftEditorCheck(t *testing.T) {
	m, _ := newTestModel(t, 1)
	m.Update(keys("j"))
	rename(m, "b.txt")
	loadPatience = time.Millisecond
	t.Cleanup(func() { loadPatience = time.Minute })
	gate := make(chan struct{})
	cmd := m.runTask(&task{doing: "checking b.txt", left: "still checking b.txt in the background"}, func() taskResult {
		<-gate
		return func(bool) tea.Cmd { return nil }
	})
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	loadPatience = time.Minute
	m.Update(keys("u"))
	if m.mode != modeNormal || m.message != "still checking b.txt in the background" {
		t.Errorf("mode %d, msg %q", m.mode, m.message)
	}
	close(gate)
	m.handle(cmd())
	m.Update(keys("u"))
	if m.mode != modeConfirmUndo {
		t.Errorf("still waiting, msg %q", m.message)
	}
}

func TestCannotEditDuringUndo(t *testing.T) {
	t.Setenv("VISUAL", "true")
	m, _ := newTestModel(t, 1)
	m.Update(keys("j"))
	rename(m, "b.txt")
	m.Update(keys("u"))
	m.handle(keys("y"))
	if m.handle(keys("e")) != nil || !strings.HasPrefix(m.message, "wait for this") {
		t.Errorf("edit should wait, msg %q", m.message)
	}
	finishJob(t, m)
}

func TestLeftRenameIsFollowed(t *testing.T) {
	for _, below := range []string{"", "inner"} {
		m, dir := newTestModel(t, 0)
		os.MkdirAll(filepath.Join(dir, "sub", "inner", "deep"), 0755)
		m.reload("sub")
		finish := leaveRename(t, m, "moved")
		m.navigate(filepath.Join(dir, "sub", below), "")
		m.Update(keys("n")) // a prompt stays open, and works in the new place
		m.input.set("new")
		finish()
		if want := filepath.Join(dir, "moved", below); m.CurrentPath != want || m.input.String() != "new" {
			t.Errorf("in %s, want %s, input %q", m.CurrentPath, want, m.input.String())
		}
		press(m, tea.KeyEnter)
		if !there(dir, "moved", below, "new") || selectedName(m) != "new" {
			t.Errorf("selected %q, msg %q", selectedName(m), m.message)
		}
	}
}

func TestLeftRenameDoesNotFollowSimilarName(t *testing.T) {
	m, dir := newTestModel(t, 0)
	other := filepath.Join(dir, "sub-other")
	os.Mkdir(other, 0755)
	m.reload("sub")
	finish := leaveRename(t, m, "moved")
	m.navigate(other, "")
	finish()
	if m.CurrentPath != other {
		t.Errorf("in %s", m.CurrentPath)
	}
}

// The user can also be on the way into the folder when it's renamed.
func TestLeftRenameOfAFolderBeingLoaded(t *testing.T) {
	m, dir := newTestModel(t, 0)
	m.reload("sub")
	finish := leaveRename(t, m, "moved")
	respond := slowDisk(t)
	m.navigate(filepath.Join(dir, "sub"), "")
	if m.loading == nil {
		t.Fatal("not loading")
	}
	loadPatience = time.Minute
	respond()
	finish()
	if want := filepath.Join(dir, "moved"); m.CurrentPath != want || m.loading != nil {
		t.Errorf("in %s, want %s, msg %q", m.CurrentPath, want, m.message)
	}
	m.goBack()
	if m.CurrentPath != dir {
		t.Errorf("went back to %s", m.CurrentPath)
	}
}

func TestCursorAfterSlowDelete(t *testing.T) {
	for _, test := range []struct {
		name            string
		marks           []string
		cursor, want    string
		refresh, filter bool
	}{
		{name: "next", marks: []string{"file01.txt"}, cursor: "file01.txt", want: "file02.txt"},
		{name: "next that's left", marks: []string{"file01.txt", "file02.txt"}, cursor: "file01.txt", want: "file03.txt"},
		{name: "items above go", marks: []string{"file00.txt", "file02.txt"}, cursor: "file02.txt", want: "file03.txt"},
		{name: "before, at the end", marks: []string{"file03.txt", "file04.txt"}, cursor: "file04.txt", want: "file02.txt"},
		{name: "not deleted", marks: []string{"file00.txt", "file01.txt"}, cursor: "file03.txt", want: "file03.txt"},
		{name: "refreshed", marks: []string{"file00.txt", "file02.txt"}, cursor: "file02.txt", want: "file03.txt", refresh: true},
		{name: "refreshed at the end", marks: []string{"file03.txt", "file04.txt"}, cursor: "file04.txt", want: "file02.txt", refresh: true},
		{name: "none left", marks: []string{"file01.txt"}, cursor: "file01.txt", want: "", filter: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			tempTrash(t)
			m, _ := newTestModel(t, 5)
			if test.filter {
				m.filter = "file01"
			}
			m.reload(test.marks[0])
			for _, name := range test.marks {
				m.mark(name)
			}
			next, finish := slowTrash(t, m)
			m.Update(keys("d"))
			m.handle(keys("y"))
			loadPatience = time.Minute
			m.SelectedIdx = m.indexOf(test.cursor) // the user moves there
			for range test.marks {
				next()
				if test.refresh {
					m.refreshDue = true
					m.handle(m.syncRefresh()())
				}
			}
			finish()
			finishJob(t, m)
			if selectedName(m) != test.want {
				t.Errorf("cursor on %q, want %q", selectedName(m), test.want)
			}
		})
	}
}

func TestSlowDeleteOfTheFolderWeAreIn(t *testing.T) {
	for _, below := range []string{"", "inner"} {
		for _, key := range []string{"", "n", "/", "F", "?"} {
			tempTrash(t)
			m, dir := newTestModel(t, 1)
			os.Mkdir(filepath.Join(dir, "another"), 0755) // before it in the list
			os.Mkdir(filepath.Join(dir, "sub", "inner"), 0755)
			m.reload("sub")
			_, finish := slowTrash(t, m)
			m.Update(keys("d"))
			m.handle(keys("y"))
			loadPatience = time.Minute
			m.navigate(filepath.Join(dir, "sub", below), "")
			if key != "" {
				m.Update(keys(key))
			}
			finish()
			finishJob(t, m)
			wantMode := modeNormal // prompts were about the folder that's gone
			if key == "?" {
				wantMode = modeHelp
			}
			if m.CurrentPath != dir || m.mode != wantMode || selectedName(m) != "file00.txt" || m.message != "moved sub to Trash · u undoes" {
				t.Errorf("%q in %q: in %s, mode %d, msg %q", key, below, m.CurrentPath, m.mode, m.message)
			}
		}
	}
}

func TestCursorAfterDeleteOfTheFolderWeAreIn(t *testing.T) {
	for _, test := range []struct {
		name  string
		marks []string
		want  string
		stop  bool // the load of the folder above
	}{
		{name: "next", marks: []string{"b"}, want: "c"},
		{name: "next that's left", marks: []string{"b", "c"}, want: "d"},
		{name: "before, at the end", marks: []string{"b", "c", "d"}, want: "a"},
		{name: "stopped", marks: []string{"b", "c"}, want: "d", stop: true},
		{name: "none left", marks: []string{"a", "b", "c", "d"}, want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			tempTrash(t)
			m, dir := newTestModel(t, 0)
			os.Remove(filepath.Join(dir, "sub"))
			for _, name := range []string{"a", "b", "c", "d"} {
				os.Mkdir(filepath.Join(dir, name), 0755)
			}
			m.reload("b")
			for _, name := range test.marks {
				m.mark(name)
			}
			_, finish := slowTrash(t, m)
			m.Update(keys("d"))
			m.handle(keys("y"))
			loadPatience = time.Minute
			m.navigate(filepath.Join(dir, "b"), "")
			finish()
			<-m.job.transfer.(*trashing).done
			if test.stop {
				respond := slowDisk(t)
				m.handle(transferTickMsg{})
				if m.loading == nil {
					t.Fatal("not loading")
				}
				m.handle(tea.KeyMsg{Type: tea.KeyEsc})
				if m.CurrentPath != dir || selectedName(m) != test.want || m.indexOf("b") >= 0 {
					t.Errorf("stopped in %s on %q", m.CurrentPath, selectedName(m))
				}
				refresh := m.syncRefresh()
				if refresh == nil {
					t.Fatal("not tried again")
				}
				respond()
				m.Update(refresh())
			}
			finishJob(t, m)
			if m.CurrentPath != dir || selectedName(m) != test.want || len(m.Entries) != 4-len(test.marks) || len(m.marks) != 0 {
				t.Errorf("in %s on %q, want %q", m.CurrentPath, selectedName(m), test.want)
			}
		})
	}
}

func TestLeftRenameIsFollowedByPromptsAndClipboard(t *testing.T) {
	m, dir := newTestModel(t, 0)
	sub, moved := filepath.Join(dir, "sub"), filepath.Join(dir, "moved")
	os.WriteFile(filepath.Join(sub, "a"), nil, 0644)
	os.WriteFile(filepath.Join(sub, "b"), nil, 0644)
	m.reload("sub")
	finish := leaveRename(t, m, "moved")
	m.navigate(sub, "a")
	m.Update(keys("x"))
	pasting := m.clipboard.paths // as a job would have them
	m.Update(keys("j"))
	m.Update(keys("d"))
	count := m.deleteCount.id
	m.renaming = filepath.Join(sub, "b")
	finish()
	if m.clipboard.paths[0] != filepath.Join(moved, "a") || !m.clipboard.move || pasting[0] != filepath.Join(sub, "a") {
		t.Errorf("clipboard %+v", m.clipboard)
	}
	if want := filepath.Join(moved, "b"); m.deleting[0] != want || m.renaming != want || m.mode != modeConfirmDelete {
		t.Errorf("deleting %v, renaming %s", m.deleting, m.renaming)
	}
	if m.deleteCount.id == count {
		t.Error("what's inside wasn't counted again")
	}
	tempTrash(t)
	m.Update(keys("y"))
	if there(moved, "b") || !there(moved, "a") || m.messageErr {
		t.Errorf("not deleted, msg %q", m.message)
	}
}

func TestEscHintWhileWaiting(t *testing.T) {
	m, dir := newTestModel(t, 1)
	m.Update(keys("a"))
	m.task = &task{doing: "opening"}
	if v := ansi.Strip(m.viewFooter(100)); !strings.HasPrefix(v, " esc stop waiting") || strings.Contains(v, "unselect") {
		t.Errorf("footer %q", v)
	}
	m.task = nil
	m.loading = &dirLoad{path: dir}
	if v := ansi.Strip(m.viewFooter(100)); !strings.HasPrefix(v, " esc stop loading") {
		t.Errorf("footer %q", v)
	}
	m.loading = nil
	if v := ansi.Strip(m.viewFooter(100)); !strings.Contains(v, "esc unselect") {
		t.Errorf("footer %q", v)
	}
}

func TestFooterWhileWaiting(t *testing.T) {
	m, _ := newTestModel(t, 1)
	m.Update(keys("j"))
	for key, verb := range map[string]string{"n": "create", "f": "create", "r": "rename"} {
		m.task = nil
		m.Update(keys(key))
		if footer := ansi.Strip(m.viewFooter(100)); !strings.Contains(footer, "↵ "+verb+" · esc cancel") {
			t.Errorf("%s before: %q", key, footer)
		}
		m.task = &task{doing: "working"}
		if footer := ansi.Strip(m.viewFooter(100)); strings.Contains(footer, "↵") ||
			strings.Contains(footer, "cancel") || !strings.Contains(footer, "esc stop waiting") {
			t.Errorf("%s while waiting: %q", key, footer)
		}
		m.task = nil
		press(m, tea.KeyEsc)
	}
}

func TestProgressKeepsTheKeyVisible(t *testing.T) {
	m, _ := newTestModel(t, 1)
	for _, name := range []string{"a.txt", strings.Repeat("long-", 40), strings.Repeat("日本\n", 40)} {
		m.task = &task{doing: "renaming " + name}
		for _, width := range []int{200, 100, 80, 60} {
			status := ansi.Strip(m.viewStatus(width))
			if !strings.Contains(status, "renaming "+string([]rune(name)[:2])) ||
				!strings.Contains(status, "… · esc stops waiting") || ansi.StringWidth(status) > width {
				t.Errorf("width %d: %q", width, status)
			}
		}
	}
}

// The cursor must stay on screen in a long list too, also when it has to move.
func TestCursorInALongListAfterDeleteAndRefresh(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 60)
	m.Update(keys(".")) // .hidden is listed too
	m.reload("file40.txt")
	for _, name := range []string{"file40.txt", "file41.txt"} {
		m.mark(name)
	}
	m.Update(keys("d"))
	m.Update(keys("y"))
	check := func(want string) {
		t.Helper()
		if selectedName(m) != want || m.SelectedIdx < m.ScrollOffset || m.SelectedIdx >= m.ScrollOffset+m.listHeight() {
			t.Errorf("cursor on %q at %d with offset %d, want %q", selectedName(m), m.SelectedIdx, m.ScrollOffset, want)
		}
	}
	check("file42.txt")
	os.Remove(filepath.Join(dir, "file00.txt")) // above the cursor
	os.Remove(filepath.Join(dir, "file42.txt"))
	m.refreshDue = true
	m.handle(m.syncRefresh()())
	check("file43.txt")
}

func TestUndoDeleteOfTheFolderWeWereIn(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 1)
	m.reload("sub")
	_, finish := slowTrash(t, m)
	m.Update(keys("d"))
	m.handle(keys("y"))
	loadPatience = time.Minute
	m.navigate(filepath.Join(dir, "sub"), "")
	finish()
	finishJob(t, m)
	undo(t, m)
	if m.CurrentPath != dir || !there(dir, "sub") || selectedName(m) != "sub" {
		t.Errorf("in %s on %q, msg %q", m.CurrentPath, selectedName(m), m.message)
	}
}

// A task that hasn't finished must not hold up quitting after a delete.
func TestCtrlCDuringDeleteAndASlowCreate(t *testing.T) {
	tempTrash(t)
	m, dir := newTestModel(t, 2)
	_, finish := slowTrash(t, m)
	startSlowDelete(t, m)
	respond := slowly(t, &createDir, slowCreate)
	m.Update(keys("n"))
	m.input.set("new")
	cmd := startSlow(t, m, tea.KeyMsg{Type: tea.KeyEnter}, "creating")
	if m.handle(keyCtrlC) != nil {
		t.Fatal("quit in the middle of an item")
	}
	finish()
	<-m.job.transfer.(*trashing).done
	if !isQuit(m.handle(transferTickMsg{})) || m.ShouldPrintPath {
		t.Error("didn't quit")
	}
	if !there(dir, "file01.txt") {
		t.Error("went on deleting")
	}
	respond()
	cmd() // so it isn't still creating while the folder is removed
}
