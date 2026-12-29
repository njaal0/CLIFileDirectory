package ui

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

// editNames presses R and edits the names with edit, without a terminal. It
// returns the names that were opened.
func editNames(t *testing.T, m *Model, edit func(file string) error) []string {
	t.Helper()
	var opened []string
	var file string
	old := writeNames
	writeNames = func(names []string) (string, error) {
		var err error
		opened = names
		file, err = old(names)
		return file, err
	}
	defer func() { writeNames = old }()
	dir := m.CurrentPath
	if m.handle(keys("R")) == nil {
		t.Fatalf("no editor, msg %q", m.message)
	}
	err := edit(file)
	m.Update(namesEditedMsg{dir, opened, file, err})
	if there(filepath.Dir(file)) {
		t.Error("the temporary file is still there")
	}
	return opened
}

// save is an editor that replaces the names with text.
func save(text string) func(string) error {
	return func(file string) error { return os.WriteFile(file, []byte(text), 0600) }
}

func bulkRenameTo(t *testing.T, m *Model, text string) {
	t.Helper()
	editNames(t, m, save(text))
	if m.mode != modeConfirmRename {
		t.Fatalf("no question, msg %q", m.message)
	}
	m.Update(keys("y"))
	finishJob(t, m)
}

// editAgain presses e, and returns the file that would open in the editor.
func editAgain(t *testing.T, m *Model) (file string) {
	t.Helper()
	old := writeText
	writeText = func(text string) (string, error) {
		var err error
		file, err = old(text)
		return file, err
	}
	defer func() { writeText = old }()
	if m.handle(keys("e")) == nil || m.mode != modeNormal {
		t.Fatalf("no editor, mode %d, msg %q", m.mode, m.message)
	}
	return file
}

func TestBadNamesCanBeEditedAgain(t *testing.T) {
	m, dir := newTestModel(t, 2)
	names := []string{"sub", "file00.txt", "file01.txt"}
	// The text is kept to the byte, whatever is wrong with it.
	text := "sub\r\nb.txt\nb.txt"
	editNames(t, m, save(text))
	for _, next := range []string{"\ufeffsub\nx\n\n\n\n\ny\n", "", "sub\nx\n\xe5", "sub\nx.txt\ny.txt\n"} {
		if m.mode != modeFixNames {
			t.Fatalf("%q: mode %d, msg %q", text, m.mode, m.message)
		}
		file := editAgain(t, m)
		if got, err := os.ReadFile(file); string(got) != text || err != nil {
			t.Errorf("opened %q, want %q", got, text)
		}
		text = next
		save(text)(file)
		m.Update(namesEditedMsg{dir, names, file, nil})
		if there(filepath.Dir(file)) {
			t.Error("the temporary file is still there")
		}
	}
	if m.mode != modeConfirmRename || !there(dir, "file00.txt") {
		t.Fatalf("no question, mode %d, msg %q", m.mode, m.message)
	}
	m.Update(keys("y"))
	finishJob(t, m)
	if there(dir, "file00.txt") || !there(dir, "x.txt") || !there(dir, "y.txt") {
		t.Errorf("not renamed, msg %q", m.message)
	}
}

func TestBadNamesSurviveAFullDisk(t *testing.T) {
	m, _ := newTestModel(t, 1)
	editNames(t, m, save("sub\nsub\n"))
	old := writeText
	writeText = func(string) (string, error) { return "", errors.New("no space left") }
	m.Update(keys("e"))
	writeText = old
	if m.mode != modeFixNames || !m.messageErr || !strings.Contains(m.message, "no space left") {
		t.Fatalf("mode %d, msg %q", m.mode, m.message)
	}
	file := editAgain(t, m)
	if got, _ := os.ReadFile(file); string(got) != "sub\nsub\n" {
		t.Errorf("opened %q", got)
	}
	m.namesFiles.remove(file)
}

func TestBadNamesQuestionShowsKeysOnNarrowScreens(t *testing.T) {
	m, _ := newTestModel(t, 1)
	long := strings.Repeat("long-", 20)
	editNames(t, m, save(long+"\n"+long+"\n"))
	v := ansi.Strip(m.viewFooter(80))
	if !strings.HasSuffix(v, "… · e edit again · any other key cancels") || ansi.StringWidth(v) > 80 {
		t.Errorf("got %q", v)
	}
}

func TestQuittingRemovesTheNamesFile(t *testing.T) {
	m, _ := newTestModel(t, 1)
	file := ""
	old := writeNames
	writeNames = func(names []string) (string, error) {
		var err error
		file, err = old(names)
		return file, err
	}
	defer func() { writeNames = old }()
	m.handle(keys("R"))
	if !there(file) {
		t.Fatal("no file")
	}
	if !isQuit(m.handle(keyCtrlC)) || there(filepath.Dir(file)) {
		t.Error("the temporary file is still there")
	}
}

// label writes each file's original name in it, to follow where it goes.
func label(dir string, names ...string) {
	for _, name := range names {
		os.WriteFile(filepath.Join(dir, name), []byte(name), 0644)
	}
}

func holds(dir, name string) string {
	data, _ := os.ReadFile(filepath.Join(dir, name))
	return string(data)
}

func TestBulkRenameSelected(t *testing.T) {
	m, dir := newTestModel(t, 3)
	label(dir, "file00.txt", "file01.txt", "file02.txt")
	m.Update(keys("S")) // the file has the order on screen
	m.mark("file00.txt")
	m.mark("file02.txt")
	m.filter = "file00" // hides file02.txt, which is still selected
	m.reload("file00.txt")
	if v := ansi.Strip(m.viewFooter(100)); !strings.Contains(v, "R rename 2") {
		t.Errorf("footer %q", v)
	}

	opened := editNames(t, m, save("two.txt\nfile00 new.txt\n"))
	if !slices.Equal(opened, []string{"file02.txt", "file00.txt"}) {
		t.Errorf("opened %q", opened)
	}
	if v := ansi.Strip(m.viewFooter(100)); !strings.Contains(v, "Rename 2 items (“file02.txt” to “two.txt”, …)?  y yes") {
		t.Errorf("question %q", v)
	}
	m.Update(keys("y"))
	finishJob(t, m)
	if holds(dir, "two.txt") != "file02.txt" || holds(dir, "file00 new.txt") != "file00.txt" || !there(dir, "file01.txt") {
		t.Errorf("not renamed, msg %q", m.message)
	}
	if len(m.marks) != 2 || !m.marks["two.txt"] || !m.marks["file00 new.txt"] || selectedName(m) != "file00 new.txt" {
		t.Errorf("marks %v, cursor on %q", m.marks, selectedName(m))
	}
	if m.message != "renamed 2 items · u undoes" || len(m.undo) != 1 {
		t.Errorf("msg %q, %d steps", m.message, len(m.undo))
	}

	m.Update(keys("u"))
	if v := ansi.Strip(m.viewFooter(100)); !strings.Contains(v, "Rename 2 items back to what they were called?") {
		t.Errorf("question %q", v)
	}
	m.Update(keys("y"))
	finishJob(t, m)
	if holds(dir, "file00.txt") != "file00.txt" || holds(dir, "file02.txt") != "file02.txt" || there(dir, "two.txt") {
		t.Error("not undone")
	}
	if m.message != "renamed 2 items back" || len(m.undo) != 0 || !m.marks["file02.txt"] || selectedName(m) != "file00.txt" {
		t.Errorf("msg %q, marks %v, cursor on %q", m.message, m.marks, selectedName(m))
	}
}

func TestBulkRenameSwapsChainsAndCycles(t *testing.T) {
	for _, to := range []string{"sub b a c", "sub b c d", "sub c a b", "sub A b c"} {
		m, dir := newTestModel(t, 0)
		label(dir, "a", "b", "c")
		m.reload("a")
		m.mark("b")
		m.Update(keys("a")) // all
		text := strings.ReplaceAll(to, " ", "\n")
		bulkRenameTo(t, m, text)
		for i, name := range strings.Fields(to)[1:] {
			if got, want := holds(dir, name), []string{"a", "b", "c"}[i]; got != want {
				t.Errorf("%s: %s holds %q, want %q, msg %q", to, name, got, want, m.message)
			}
		}
		if want := strings.Fields(to)[1]; selectedName(m) != want || len(m.marks) != 4 || m.messageErr {
			t.Errorf("%s: cursor on %q, marks %v, msg %q", to, selectedName(m), m.marks, m.message)
		}
		undo(t, m)
		for _, name := range []string{"a", "b", "c"} {
			if holds(dir, name) != name {
				t.Errorf("%s: %s holds %q after undo", to, name, holds(dir, name))
			}
		}
		if selectedName(m) != "a" || len(m.undo) != 0 || len(m.marks) != 4 {
			t.Errorf("%s: cursor on %q, %d steps, msg %q", to, selectedName(m), len(m.undo), m.message)
		}
	}
}

func TestBulkRenameSwapMarksTheSameItem(t *testing.T) {
	m, dir := newTestModel(t, 0)
	label(dir, "a", "b")
	m.reload("a")
	m.Update(keys("x")) // ready to move a
	editNames(t, m, save("sub\nb\na\n"))
	m.mark("a")
	m.Update(keys("y"))
	finishJob(t, m)
	if len(m.marks) != 1 || !m.marks["b"] || m.clipboard.paths[0] != filepath.Join(dir, "b") {
		t.Errorf("marks %v, clipboard %v", m.marks, m.clipboard.paths)
	}
}

func TestBulkRenameFileFormats(t *testing.T) {
	for _, text := range []string{"sub\r\nb.txt\r\n", "sub\nb.txt", "sub\nb.txt\n\n", "\ufeffsub\nb.txt\n"} {
		m, dir := newTestModel(t, 1)
		bulkRenameTo(t, m, text)
		if !there(dir, "b.txt") || !there(dir, "sub") {
			t.Errorf("%q: msg %q", text, m.message)
		}
	}
	m, dir := newTestModel(t, 1)
	bulkRenameTo(t, m, "sub\n  two  spaces .txt \n")
	if !there(dir, "  two  spaces .txt ") {
		t.Errorf("spaces were changed, msg %q", m.message)
	}
}

func TestBulkRenameThatChangesNothing(t *testing.T) {
	for _, test := range []struct{ text, want string }{
		{"file00.txt\nfile01.txt\nbl\u00e5\n", "no names were changed, so nothing was renamed"},
		// These can be edited again.
		{"file00.txt\nx\n", "3 names were opened but 2 came back"},
		{"", "3 names were opened but 0 came back"},
		{"a\nb\nc\nd\n", "3 names were opened but 4 came back"},
		{"x\nx\nc\n", `file01.txt: "x" is used twice`},
		{"x\nsub\nc\n", `file01.txt: "sub" already exists`},
		{"x\n\nc\n", "file01.txt: name cannot be empty"},
		{"x\n../y\nc\n", "file01.txt: name cannot contain /"},
		{"x\ny\tz\nc\n", "file01.txt: name cannot contain line breaks or other control characters"},
		{"x\ny\nbl\xe5\n", "the names were saved in another encoding than UTF-8"},
	} {
		m, dir := newTestModel(t, 2)
		os.WriteFile(filepath.Join(dir, "bla\u030a"), nil, 0644)
		m.reload("sub")
		m.toggleMarkAll()
		delete(m.marks, "sub")
		lines := strings.SplitAfter(test.text, "\n")
		if len(lines) == 4 { // blå comes first in the list
			lines = []string{lines[2], lines[0], lines[1]}
		}
		opened := editNames(t, m, save(strings.Join(lines, "")))
		if m.mode == modeFixNames {
			if m.badNames.problem != test.want || m.message != "" {
				t.Errorf("%q: problem %q, msg %q", test.text, m.badNames.problem, m.message)
			}
			if v := ansi.Strip(m.viewFooter(200)); v != " "+test.want+" · e edit again · any other key cancels" {
				t.Errorf("%q: question %q", test.text, v)
			}
			press(m, tea.KeyEnter)
			test.want = "nothing was renamed"
		}
		if m.message != test.want || m.mode != modeNormal || m.job != nil || len(m.undo) != 0 {
			t.Errorf("%q: mode %d, msg %q", test.text, m.mode, m.message)
		}
		if len(opened) != 3 {
			t.Errorf("opened %q", opened)
		}
		for _, name := range []string{"file00.txt", "file01.txt", "bla\u030a"} {
			if !there(dir, name) {
				t.Errorf("%q: %s is gone", test.text, name)
			}
		}
	}
}

func TestBulkRenameEditorFails(t *testing.T) {
	needSh(t)
	t.Setenv("VISUAL", "no-such-editor-navcd")
	for editor, want := range map[string]string{
		"false":           "the editor failed",
		editorCommand():   `can't find the editor "no-such-editor-navcd"`,
		"echo x >\"$1\";": "2 names were opened but 1 came back",
	} {
		m, dir := newTestModel(t, 1)
		editNames(t, m, func(file string) error {
			if strings.HasPrefix(editor, "echo") {
				return editorFor("f() { "+editor+" }; f", file).Run()
			}
			os.WriteFile(file, []byte("x\ny\n"), 0600)
			return editorFor(editor, file).Run()
		})
		if strings.HasPrefix(editor, "echo") { // it worked, but the names can't be used
			if m.mode != modeFixNames || m.badNames.problem != want || !there(dir, "file00.txt") {
				t.Errorf("%s: mode %d, problem %q", editor, m.mode, m.badNames.problem)
			}
			continue
		}
		if !m.messageErr || !strings.Contains(m.message, want) || !strings.HasSuffix(m.message, "so nothing was renamed") ||
			m.mode != modeNormal || !there(dir, "file00.txt") {
			t.Errorf("%s: mode %d, msg %q", editor, m.mode, m.message)
		}
	}
}

func TestBulkRenameFileIsPrivate(t *testing.T) {
	file, err := writeNamesFile([]string{"b", "a å"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(file)
	defer os.RemoveAll(dir)
	info, _ := os.Stat(file)
	folder, _ := os.Stat(dir)
	if filepath.Ext(file) != ".txt" || filepath.Dir(dir) != filepath.Clean(os.TempDir()) {
		t.Errorf("it's %s", file)
	}
	if runtime.GOOS != "windows" && (info.Mode().Perm() != 0600 || folder.Mode().Perm() != 0700) {
		t.Errorf("mode %v in a folder with mode %v", info.Mode(), folder.Mode())
	}
	if got, _ := os.ReadFile(file); string(got) != "b\na å\n" {
		t.Errorf("got %q", got)
	}
}

func TestBulkRenameRefusesNamesThatAreNotText(t *testing.T) {
	for _, name := range []string{"two\nlines", "esc\x1b", "sep\u2028", "\ufeffbom", "latin\xe5"} {
		if editable(name) {
			t.Errorf("%q isn't safe", name)
		}
	}
	m, dir := newTestModel(t, 1)
	os.WriteFile(filepath.Join(dir, "two\nlines"), nil, 0644)
	m.reload("")
	if m.handle(keys("R")) != nil || !m.messageErr || !strings.Contains(m.View(), "“two·lines” can't be edited as text") {
		t.Errorf("msg %q", m.message)
	}
	m.mark("file00.txt") // the others can still be renamed
	bulkRenameTo(t, m, "b.txt\n")
	if !there(dir, "b.txt") {
		t.Errorf("msg %q", m.message)
	}
}

func TestBulkRenameNeedsAYes(t *testing.T) {
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyEsc}, keys("n"), keys("R")} {
		m, dir := newTestModel(t, 1)
		editNames(t, m, save("sub\nb.txt\n"))
		if v := ansi.Strip(m.View()); !strings.Contains(v, "Rename “file00.txt” to “b.txt”?") {
			t.Errorf("question:\n%s", v)
		}
		m.Update(key)
		if there(dir, "b.txt") || m.mode != modeNormal || m.job != nil || m.message != "nothing was renamed" {
			t.Errorf("%s: mode %d, msg %q", key, m.mode, m.message)
		}
	}
}

func TestBulkRenameWithNothingToRename(t *testing.T) {
	m, _ := newTestModel(t, 0)
	m.filter = "nothing"
	m.refilter()
	if m.handle(keys("R")) != nil || m.message != "nothing to rename" {
		t.Errorf("msg %q", m.message)
	}
}

func TestBulkRenameWhenANameIsTakenAfterTheQuestion(t *testing.T) {
	m, dir := newTestModel(t, 2)
	editNames(t, m, save("sub\nx\ny\n"))
	label(dir, "y")
	m.Update(keys("y"))
	finishJob(t, m)
	if holds(dir, "y") != "y" || there(dir, "x") || len(m.undo) != 0 ||
		m.message != `1 failed (file01.txt: "y" already exists) · nothing renamed` {
		t.Errorf("msg %q", m.message)
	}
}

func TestPartlyUndoneBulkRenameCanBeRetried(t *testing.T) {
	m, dir := newTestModel(t, 0)
	label(dir, "a", "b", "c")
	m.reload("a")
	bulkRenameTo(t, m, "sub\nb\na\nx\n")
	os.WriteFile(filepath.Join(dir, "c"), []byte("new"), 0644)
	undo(t, m)
	if holds(dir, "a") != "a" || holds(dir, "b") != "b" || holds(dir, "c") != "new" || holds(dir, "x") != "c" {
		t.Error("the swap wasn't undone, or a file was overwritten")
	}
	if !m.messageErr || !strings.Contains(m.message, `"c" already exists`) || !strings.Contains(m.message, "renamed 2 items back") ||
		len(m.undo) != 1 || len(m.undo[0].moves) != 1 {
		t.Fatalf("msg %q, steps %+v", m.message, m.undo)
	}
	os.Remove(filepath.Join(dir, "c"))
	undo(t, m)
	if holds(dir, "c") != "c" || len(m.undo) != 0 || m.message != "renamed back to c" {
		t.Errorf("retry failed, msg %q", m.message)
	}
}

// fakeJob has already finished with some results.
type fakeJob []fs.TransferResult

func (f fakeJob) Status() fs.TransferStatus { return fs.TransferStatus{Done: true, Results: f} }
func (f fakeJob) Cancel()                   {}

func TestTemporaryNamesAreReportedAndCanBeUndone(t *testing.T) {
	m, dir := newTestModel(t, 0)
	label(dir, "b")
	a, b, temporary := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "navcd-renaming-1")
	os.WriteFile(temporary, []byte("a"), 0644)
	m.reload("")
	job := &transferJob{rename: true, srcs: []string{b, a}}
	m.trackRenames(job)
	job.transfer = fakeJob{
		{Src: b, Err: errors.New("disk error")},
		{Src: a, Dst: temporary, Err: errors.New("is now called navcd-renaming-1: disk error"), Moved: fs.RecordMove(a, temporary)},
	}
	m.job = job
	finishJob(t, m)
	if !strings.HasPrefix(m.message, "2 failed (a: is now called navcd-renaming-1: disk error) · nothing renamed") || len(m.undo) != 1 {
		t.Fatalf("msg %q, %d steps", m.message, len(m.undo))
	}

	// The same can happen when undoing. It's then found where it was left.
	other := filepath.Join(dir, "navcd-renaming-2")
	os.Rename(temporary, other)
	step := m.undo[0]
	m.undo = nil
	job = &transferJob{undo: &step, srcs: []string{temporary}}
	m.trackRenames(job)
	job.transfer = fakeJob{{Src: temporary, Dst: other, Err: errors.New("is now called navcd-renaming-2: disk error")}}
	m.job = job
	finishJob(t, m)
	if !strings.HasPrefix(m.message, "1 failed (navcd-renaming-1: is now called navcd-renaming-2") || len(m.undo) != 1 {
		t.Fatalf("msg %q, %d steps", m.message, len(m.undo))
	}
	undo(t, m)
	if holds(dir, "a") != "a" || there(other) {
		t.Errorf("not put back, msg %q", m.message)
	}
}

func TestBulkRenameOnASlowDisk(t *testing.T) {
	slowCheck := func(check func(string, []string, []string) error, wait func()) func(string, []string, []string) error {
		return func(dir string, from, to []string) error {
			wait()
			return check(dir, from, to)
		}
	}
	for _, leave := range []bool{false, true} {
		m, dir := newTestModel(t, 1)
		file, _ := m.namesFiles.create(func() (string, error) { return writeNamesFile([]string{"sub", "file00.txt"}) })
		os.WriteFile(file, []byte("sub\nb.txt\n"), 0600)
		respond := slowly(t, &checkNames, slowCheck)
		cmd := m.handle(namesEditedMsg{dir, []string{"sub", "file00.txt"}, file, nil})
		if cmd == nil || !strings.Contains(ansi.Strip(m.View()), "checking the new names… · esc stops waiting") {
			t.Fatalf("not waiting:\n%s", ansi.Strip(m.View()))
		}
		if m.handle(keys("y")) != nil || m.job != nil {
			t.Error("answered a question that isn't there yet")
		}
		if leave {
			m.handle(tea.KeyMsg{Type: tea.KeyEsc})
		}
		respond()
		m.Update(cmd())
		if leave {
			if m.mode != modeNormal || m.message != "stopped checking the names, so nothing was renamed" || len(m.left) != 0 {
				t.Errorf("mode %d, msg %q", m.mode, m.message)
			}
			continue
		}
		// The question is about the folder where it was asked.
		m.CurrentPath = filepath.Join(dir, "sub")
		m.Update(keys("y"))
		finishJob(t, m)
		if !there(dir, "b.txt") || m.messageErr {
			t.Errorf("not renamed, msg %q", m.message)
		}
	}
}

func TestLeavingBeforeTheEditorOpens(t *testing.T) {
	m, _ := newTestModel(t, 1)
	written := make(chan string, 1)
	respond := slowly(t, &writeNames, func(write func([]string) (string, error), wait func()) func([]string) (string, error) {
		return func(names []string) (string, error) {
			wait()
			file, err := write(names)
			written <- file
			return file, err
		}
	})
	cmd := startSlow(t, m, keys("R"), "opening 2 items…")
	m.handle(tea.KeyMsg{Type: tea.KeyEsc})
	respond()
	if m.handle(cmd()) != nil {
		t.Error("the editor opened anyway")
	}
	file := <-written
	for deadline := time.Now().Add(10 * time.Second); there(filepath.Dir(file)); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the temporary file is still there")
		}
	}
}

func TestKeysDuringBulkRename(t *testing.T) {
	t.Setenv("VISUAL", "true")
	m, dir := newTestModel(t, 2)
	editNames(t, m, save("sub\nfile01.txt\nfile00.txt\n"))
	m.Update(keys("y"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "renaming 1/2") {
		t.Errorf("no progress:\n%s", v)
	}
	for _, key := range []string{"q", "v", "r", "R", "d", "u", "c", "x", "e"} {
		if m.handle(keys(key)) != nil || m.mode != modeNormal || !strings.HasPrefix(m.message, "wait for this") {
			t.Errorf("%s should wait, msg %q", key, m.message)
		}
	}
	m.refreshDue = true
	if m.syncRefresh() != nil {
		t.Error("the list was read halfway")
	}

	// In a list read during the job, a name could be of either item.
	m.mark("file00.txt")
	m.reload("file00.txt")
	finishJob(t, m)
	if len(m.marks) != 0 || !there(dir, "file00.txt") {
		t.Errorf("marks %v", m.marks)
	}
}

func TestBulkRenameWaitsForLeftTasks(t *testing.T) {
	m, _ := newTestModel(t, 2)
	m.reload("file00.txt")
	finish := leaveRename(t, m, "b.txt")
	if m.handle(keys("R")) != nil || m.message != "still renaming file00.txt in the background" {
		t.Errorf("msg %q", m.message)
	}
	finish()
}

func TestBulkRenameFollowsTheFolderWeAreIn(t *testing.T) {
	m, dir := newTestModel(t, 0)
	for _, name := range []string{"one", "two"} {
		os.MkdirAll(filepath.Join(dir, name, "inner"), 0755)
	}
	os.Mkdir(filepath.Join(dir, "one", "inner", "x"), 0755)
	m.reload("one")
	editNames(t, m, save("two\nsub\none\n")) // one, sub, two
	m.Update(keys("y"))
	m.CurrentPath = filepath.Join(dir, "one", "inner")
	finishJob(t, m)
	if want := filepath.Join(dir, "two", "inner"); m.CurrentPath != want || selectedName(m) != "x" {
		t.Errorf("in %s, want %s, msg %q", m.CurrentPath, want, m.message)
	}
	undo(t, m)
	if want := filepath.Join(dir, "one", "inner"); m.CurrentPath != want || selectedName(m) != "x" {
		t.Errorf("in %s, want %s, msg %q", m.CurrentPath, want, m.message)
	}
}

func TestCapitalRIsTextInPrompts(t *testing.T) {
	m, _ := newTestModel(t, 1)
	for _, key := range []string{"/", "n", "f", "r", "tab", "F"} {
		if key == "tab" {
			press(m, tea.KeyTab)
		} else {
			m.Update(keys(key))
		}
		m.input.set("")
		m.Update(keys("R"))
		if m.input.String() != "R" || m.task != nil {
			t.Errorf("%s: input %q", key, m.input.String())
		}
		press(m, tea.KeyEsc)
	}
}

func TestHelpMentionsBulkRename(t *testing.T) {
	if help := ansi.Strip(strings.Join(helpContent(100, 100), "\n")); !strings.Contains(help, "R             rename several in $EDITOR") {
		t.Errorf("got:\n%s", help)
	}
}

// backingUp is an editor that leaves a backup next to the file, like nano -B.
func backingUp(text string) func(string) error {
	return func(file string) error {
		old, _ := os.ReadFile(file)
		return errors.Join(os.WriteFile(file+"~", old, 0600), os.WriteFile(file, []byte(text), 0600))
	}
}

func TestEditorBackupsAreRemoved(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp) // on Windows
	os.WriteFile(filepath.Join(temp, "other"), nil, 0644)
	clean := func(when string) {
		t.Helper()
		if left, _ := os.ReadDir(temp); len(left) != 1 || !there(temp, "other") {
			t.Errorf("%s: %v is left", when, left)
		}
	}
	m, dir := newTestModel(t, 1)
	names := []string{"sub", "file00.txt"}
	editNames(t, m, backingUp("sub\nsub\n"))
	clean("after editing")

	file := editAgain(t, m)
	backingUp("sub\nb.txt\n")(file)
	m.Update(namesEditedMsg{dir, names, file, nil})
	clean("after editing again")

	for _, quit := range []tea.KeyMsg{keys("q"), keyCtrlC} {
		if m.mode == modeConfirmRename {
			press(m, tea.KeyEsc)
		}
		if m.handle(keys("R")) == nil {
			t.Fatal("no editor")
		}
		file := m.namesFiles.paths[0]
		backingUp("x\ny\n")(file)
		if !isQuit(m.handle(quit)) {
			t.Fatalf("%s didn't quit", quit)
		}
		clean("after " + quit.String())
	}

	// A file we didn't make is left alone, and so is what's next to it.
	m.namesFiles.remove(filepath.Join(temp, "other"))
	clean("after removing another file")
}

func TestBulkRenameQuestionShowsTheFirstChange(t *testing.T) {
	long := strings.Repeat("long-", 20)
	for _, test := range []struct {
		from, to string
		more     int
		width    int
		want     string
	}{
		{"a", "b", 39, 120, "Rename 40 items (“a” to “b”, …)?  y yes · e edit again · any other key cancels"},
		{"a", "b", 39, 80, "Rename 40 items (“a” to “b”, …)?  y yes · e edit again · any other key cancels"},
		{"a", "b", 0, 80, "Rename “a” to “b”?  y yes · e edit again · any other key cancels"},
		{"holiday.jpg", "beach.jpg", 39, 80, "Rename 40 items (“holiday.…” to “beach.jpg”, …)?  y yes · any other key cancels"},
		{"a.jpg", long + "1", 39, 80, "Rename 40 items (“a.jpg” to “long-long-lo…”, …)?  y yes · any other key cancels"},
		// Their beginnings don't show the difference.
		{long + "001.jpg", long + "002.jpg", 39, 80, "Rename 40 items (“…-001.jpg” to “…-002.jpg”, …)?  y yes · any other key cancels"},
		{long + "001.jpg", long + "002.jpg", 9999, 80, "Rename 10000 items (“…01.jpg” to “…02.jpg”, …)?  y yes · any other key cancels"},
		{long + "001.jpg", long + "002.jpg", 39, 120, "Rename 40 items (“…ng-long-long-001.jpg” to “…ng-long-long-002.jpg”, …)?  y yes · e edit again · any other key cancels"},
	} {
		m, _ := newTestModel(t, 0)
		m.bulk = &bulkRename{from: []string{test.from}, to: []string{test.to}}
		for range test.more {
			m.bulk.from, m.bulk.to = append(m.bulk.from, "x"), append(m.bulk.to, "y")
		}
		m.mode = modeConfirmRename
		if v := ansi.Strip(m.viewFooter(test.width)); v != " "+test.want || ansi.StringWidth(v) > test.width {
			t.Errorf("got  %q, %d wide,\nwant %q", v, ansi.StringWidth(v), test.want)
		}
	}
}

func TestNewNamesCanBeEditedAgainFromTheQuestion(t *testing.T) {
	m, dir := newTestModel(t, 2)
	text := "sub\nx.txt\ny.txt\n"
	editNames(t, m, save(text))
	old := writeText
	writeText = func(string) (string, error) { return "", errors.New("no space left") }
	m.Update(keys("e"))
	writeText = old
	if v := ansi.Strip(m.viewFooter(80)); v != " nothing was renamed yet · e edit again · any other key cancels" ||
		!strings.Contains(m.message, "no space left") {
		t.Errorf("question %q, msg %q", v, m.message)
	}
	press(m, tea.KeyEsc)

	editNames(t, m, save(text))
	file := editAgain(t, m)
	if got, _ := os.ReadFile(file); string(got) != text || m.bulk != nil {
		t.Errorf("opened %q", got)
	}
	save("sub\nx.txt\nz.txt\n")(file)
	m.Update(namesEditedMsg{dir, []string{"sub", "file00.txt", "file01.txt"}, file, nil})
	m.Update(keys("y"))
	finishJob(t, m)
	if !there(dir, "x.txt") || !there(dir, "z.txt") || there(dir, "y.txt") || there(dir, "file01.txt") {
		t.Errorf("not renamed, msg %q", m.message)
	}
}

// Some disks list these names in another way than they are typed.
func TestBulkRenameFollowsNamesWithAccents(t *testing.T) {
	m, dir := newTestModel(t, 0)
	label(dir, "a", "b")
	m.reload("a")
	m.toggleMarkAll()
	delete(m.marks, "sub")
	bulkRenameTo(t, m, "bl\u00e5\ncaf\u00e9\n")
	if len(m.marks) != 2 || holds(dir, selectedName(m)) != "a" {
		t.Errorf("cursor on %q, marks %v, msg %q", selectedName(m), m.marks, m.message)
	}
	bulkRenameTo(t, m, "caf\u00e9\nbl\u00e5\n") // swap
	if len(m.marks) != 2 || holds(dir, selectedName(m)) != "a" || holds(dir, "caf\u00e9") != "a" {
		t.Errorf("cursor on %q, marks %v, msg %q", selectedName(m), m.marks, m.message)
	}
	undo(t, m)
	undo(t, m)
	if holds(dir, "a") != "a" || holds(dir, "b") != "b" || len(m.marks) != 2 || selectedName(m) != "a" {
		t.Errorf("cursor on %q, marks %v, msg %q", selectedName(m), m.marks, m.message)
	}
}

func TestSearchClosesWhenTheFolderIsRenamed(t *testing.T) {
	searches := fakeSearches(t)
	for _, key := range []string{"T", "F"} {
		m, dir := newTestModel(t, 0)
		sub := filepath.Join(dir, "sub")
		writeFile(t, sub, "a.txt", "")
		label(dir, "b")
		in := func(when, name string) {
			t.Helper()
			for _, s := range *searches {
				if !s.stopped {
					t.Errorf("%s, %s: the search goes on", key, when)
				}
			}
			if want := filepath.Join(dir, name); m.mode != modeNormal || m.picker.finder != nil || m.CurrentPath != want {
				t.Errorf("%s, %s: mode %d in %s, want %s", key, when, m.mode, m.CurrentPath, want)
			}
		}
		search := func() {
			t.Helper()
			m.CurrentPath = filepath.Join(dir, selectedName(m)) // the job can have moved it already
			m.Update(keys(key))
			m.Update(keys("abc"))
			m.Update(textTickMsg{m.picker.id})
			if !m.searching() {
				t.Fatalf("%s: mode %d", key, m.mode)
			}
			finishJob(t, m)
		}

		m.reload("sub")
		editNames(t, m, save("new\nc\n"))
		m.Update(keys("y"))
		search()
		in("renamed", "new")

		m.goUp()
		m.Update(keys("u"))
		m.Update(keys("y"))
		search()
		in("undone", "sub")
	}
}

func TestBulkRenameProblemsFitOnScreen(t *testing.T) {
	for _, name := range []string{"c.txt", strings.Repeat("c", 200)} {
		m, dir := newTestModel(t, 0)
		label(dir, name)
		m.reload("")
		editNames(t, m, save("sub\n"+strings.Repeat("n", 300)+"\n"))
		if m.mode != modeFixNames {
			t.Fatalf("mode %d, msg %q", m.mode, m.message)
		}
		v := ansi.Strip(m.viewFooter(80))
		if !strings.Contains(v, ": file name too long · e edit again") || ansi.StringWidth(v) > 80 {
			t.Errorf("got %q", v)
		}
	}
}

func TestLongEditorSettingFitsOnScreen(t *testing.T) {
	needSh(t)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "/"+strings.Repeat("long/", 30)+"editor")
	m, _ := newTestModel(t, 1)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	editNames(t, m, func(file string) error { return editorFor(editorCommand(), file).Run() })
	v := ansi.Strip(m.viewStatus(80))
	if !strings.Contains(v, "can't find the editor") || !strings.Contains(v, "($EDITOR), so nothing was renamed") {
		t.Errorf("got %q", v)
	}
}
