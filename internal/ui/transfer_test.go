package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

func finishJob(t *testing.T, m *Model) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); m.job != nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("transfer didn't finish")
		}
		m.Update(transferTickMsg{})
	}
}

func space(m *Model) { m.Update(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}) }

func there(path ...string) bool {
	_, err := os.Lstat(filepath.Join(path...))
	return err == nil
}

// startBigCopy begins a copy that won't finish on its own during a test.
func startBigCopy(t *testing.T, m *Model, dir string) {
	t.Helper()
	big := filepath.Join(dir, "big")
	os.WriteFile(big, nil, 0644)
	if err := os.Truncate(big, 64<<30); err != nil { // sparse, so takes no space
		t.Skip("large sparse files not supported:", err)
	}
	m.reload("big")
	m.Update(keys("c"))
	m.Update(keys("v"))
	for m.job.transfer.Status().Bytes == 0 {
		time.Sleep(time.Millisecond)
	}
	m.Update(transferTickMsg{})
}

func TestSelectAndMove(t *testing.T) {
	m, dir := newTestModel(t, 3) // sub, file00, file01, file02
	m.Update(keys("j"))
	space(m)
	space(m)
	if len(m.marks) != 2 || selectedName(m) != "file02.txt" {
		t.Fatalf("selected %v, cursor on %s", m.marks, selectedName(m))
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "2 selected") || !strings.Contains(v, "cut 2") {
		t.Errorf("selection not shown:\n%s", v)
	}
	m.Update(keys("x"))
	m.navigate(filepath.Join(dir, "sub"), "")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "move 2 here") {
		t.Errorf("paste not shown:\n%s", v)
	}
	m.Update(keys("v"))
	finishJob(t, m)
	if !there(dir, "sub", "file00.txt") || !there(dir, "sub", "file01.txt") ||
		there(dir, "file00.txt") || !there(dir, "file02.txt") {
		t.Error("wrong files moved")
	}
	if len(m.clipboard.paths) != 0 || selectedName(m) != "file00.txt" || m.message != "moved 2 items · u undoes" {
		t.Errorf("clipboard %v, cursor on %s, msg %q", m.clipboard, selectedName(m), m.message)
	}
}

func TestCopyCanBePastedTwice(t *testing.T) {
	m, dir := newTestModel(t, 1)
	m.Update(keys("j"))
	m.Update(keys("c"))
	for i := 0; i < 2; i++ {
		m.Update(keys("v"))
		finishJob(t, m)
	}
	if !there(dir, "file00.txt") || !there(dir, "file00 2.txt") || !there(dir, "file00 3.txt") {
		t.Error("copies missing")
	}
	if !strings.Contains(m.message, "1 renamed") {
		t.Errorf("msg %q", m.message)
	}
}

func TestFailedMoveStaysOnClipboard(t *testing.T) {
	m, dir := newTestModel(t, 2)
	m.Update(keys("j"))
	space(m)
	space(m)
	m.Update(keys("x"))
	os.Remove(filepath.Join(dir, "file00.txt"))
	m.navigate(filepath.Join(dir, "sub"), "")
	m.Update(keys("v"))
	finishJob(t, m)
	if !m.messageErr || !strings.Contains(m.message, "1 failed (file00.txt") || !strings.Contains(m.message, "moved file01.txt") {
		t.Errorf("msg %q", m.message)
	}
	if len(m.clipboard.paths) != 1 || !m.clipboard.move {
		t.Errorf("clipboard %+v", m.clipboard)
	}
}

func TestSelectionIsClearedWhenLeavingFolder(t *testing.T) {
	m, dir := newTestModel(t, 2)
	m.Update(keys("a"))
	if len(m.marks) != 3 { // hidden files aren't included
		t.Errorf("selected %v", m.marks)
	}
	m.Update(keys("a"))
	if len(m.marks) != 0 {
		t.Error("pressing a again should unselect all")
	}
	m.Update(keys("a"))
	m.navigate(filepath.Join(dir, "sub"), "")
	if len(m.marks) != 0 {
		t.Error("selection followed us to another folder")
	}
}

func TestTrashSelectedIncludingFilteredOut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", "")
	m, dir := newTestModel(t, 3)
	m.Update(keys("j"))
	space(m)
	space(m)
	m.filter = "file01"
	m.refreshVisible("")

	m.Update(keys("d"))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Move 2 items (1 not shown) to Trash?") {
		t.Errorf("prompt doesn't mention the filtered out file:\n%s", v)
	}
	press(m, tea.KeyEnter)
	if !there(dir, "file00.txt") || len(m.marks) != 2 {
		t.Error("cancelling should change nothing")
	}

	// What's deleted is what the prompt asked about, even if the selection or
	// the folder has changed since.
	m.Update(keys("d"))
	m.marks = map[string]bool{"file02.txt": true}
	os.WriteFile(filepath.Join(dir, "aaa"), nil, 0644)
	m.reload("")
	m.Update(keys("y"))
	if there(dir, "file00.txt") || there(dir, "file01.txt") || !there(dir, "file02.txt") || !there(dir, "aaa") {
		t.Error("wrong files deleted")
	}
}

func TestRenameKeepsItemSelected(t *testing.T) {
	m, _ := newTestModel(t, 1)
	m.Update(keys("j"))
	space(m)
	m.Update(keys("r"))
	m.input.set("new.txt")
	press(m, tea.KeyEnter)
	if len(m.marks) != 1 || !m.marks["new.txt"] {
		t.Errorf("selected %v", m.marks)
	}
}

func TestEscClearsOneThingAtATime(t *testing.T) {
	m, _ := newTestModel(t, 2)
	m.Update(keys("c"))
	m.filter = "file"
	m.refreshVisible("")
	space(m)
	press(m, tea.KeyEsc)
	if len(m.marks) != 0 || m.filter == "" {
		t.Error("first esc should only unselect")
	}
	press(m, tea.KeyEsc)
	if m.filter != "" || len(m.clipboard.paths) == 0 {
		t.Error("second esc should only clear the filter")
	}
	press(m, tea.KeyEsc)
	if len(m.clipboard.paths) != 0 {
		t.Error("third esc should clear the clipboard")
	}
}

func TestBusyWhileCopying(t *testing.T) {
	m, dir := newTestModel(t, 1)
	startBigCopy(t, m, dir)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "copying 1/1 · big") || !strings.Contains(v, "esc stop") {
		t.Errorf("progress not shown:\n%s", v)
	}
	for _, key := range []string{"q", "d", "r", "v"} {
		if cmd := m.handle(keys(key)); cmd != nil || m.mode != modeNormal || m.ShouldPrintPath {
			t.Errorf("%s should wait for the copy", key)
		}
	}
	sub := filepath.Join(dir, "sub")
	if m.navigate(sub, ""); m.CurrentPath != sub {
		t.Error("can't browse while copying")
	}

	press(m, tea.KeyEsc)
	finishJob(t, m)
	if there(dir, "big 2") || !there(dir, "big") || !strings.HasPrefix(m.message, "stopped") {
		t.Errorf("not cleaned up, msg %q", m.message)
	}
	if m.CurrentPath != sub {
		t.Error("finishing changed the folder")
	}
}

func TestCtrlCWhileCopyingCleansUpFirst(t *testing.T) {
	m, dir := newTestModel(t, 0)
	startBigCopy(t, m, dir)
	ctrlC := tea.KeyMsg{Type: tea.KeyCtrlC}
	if m.handle(ctrlC) != nil {
		t.Fatal("quit before cleaning up")
	}
	for !m.job.transfer.Status().Done {
		time.Sleep(time.Millisecond)
	}
	cmd := m.handle(transferTickMsg{})
	if cmd == nil {
		t.Fatal("didn't quit after cleaning up")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok || there(dir, "big 2") || m.ShouldPrintPath {
		t.Error("didn't clean up and quit properly")
	}
}

func TestSecondCtrlCQuitsRightAway(t *testing.T) {
	m, dir := newTestModel(t, 0)
	startBigCopy(t, m, dir)
	ctrlC := tea.KeyMsg{Type: tea.KeyCtrlC}
	m.handle(ctrlC)
	if cmd := m.handle(ctrlC); cmd == nil {
		t.Error("second ctrl+c should quit")
	}
	finishJob(t, m)
}

func TestSelectionFitsTerminal(t *testing.T) {
	m, _ := newTestModel(t, 40)
	m.Update(keys("a"))
	m.Update(keys("c"))
	m.Update(keys("a"))
	m.Update(keys("d"))
	for _, size := range [][2]int{{120, 30}, {80, 24}, {30, 8}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, mode := range []mode{modeNormal, modeConfirmDelete} {
			m.mode = mode
			for _, l := range strings.Split(m.View(), "\n") {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("%v mode %d: width %d: %q", size, mode, w, ansi.Strip(l))
				}
			}
		}
	}
}

func TestErrorReasonFitsOnScreen(t *testing.T) {
	m, _ := newTestModel(t, 1)
	path := "/" + strings.Repeat("long/", 30) + "huge.bin"
	m.report("moved b.txt", []failure{{"dir", &os.PathError{Op: "write", Path: path, Err: os.ErrPermission}}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "write huge.bin: permission denied") {
		t.Errorf("reason not visible:\n%s", v)
	}
}

func TestCopyProgress(t *testing.T) {
	m, _ := newTestModel(t, 1)
	const gb = 1 << 30
	copying := &transferJob{srcs: make([]string, 5), status: fs.TransferStatus{
		Current: "film.mov", Results: make([]fs.TransferResult, 1), Bytes: gb*12/10 + 1, Total: 4 * gb, TotalFinal: true}}
	counting := *copying
	counting.status.TotalFinal = false
	starting := *copying
	starting.status.Bytes = 0
	within := &transferJob{srcs: make([]string, 2), move: true, status: fs.TransferStatus{Current: "a", TotalFinal: true}}
	deleting := &transferJob{srcs: make([]string, 2), trash: true, status: fs.TransferStatus{Current: "a"}}
	long := *copying
	long.status.Current = strings.Repeat("long", 20) + "\n"
	for _, test := range []struct {
		job   *transferJob
		width int
		want  string
	}{
		{copying, 100, "copying 2/5 · film.mov · 1.2 GB of 4.0 GB · 30%"},
		{&counting, 100, "copying 2/5 · film.mov · 1.2 GB"},
		{&starting, 100, "copying 2/5 · film.mov · 0 B of 4.0 GB · 0%"},
		{within, 100, "moving 1/2 · a"},
		{deleting, 100, "deleting 1/2 · a"},
		{&long, 50, "copying 2/5 · longlonglo… · 1.2 GB of 4.0 GB · 30%"},
		{copying, 40, "copying 2/5 · 1.2 GB of 4.0 GB · 30%"},
		{copying, 20, "copying 2/5 · 30%"},
	} {
		if got := test.job.progress(test.width); got != test.want {
			t.Errorf("in %d: got %q, want %q", test.width, got, test.want)
		}
	}

	m.job = &long
	for _, width := range []int{120, 80, 60, 40, 24} {
		m.width = width
		if v := ansi.Strip(m.viewStatus(width)); !strings.Contains(v, " · 30% ") || ansi.StringWidth(v) != width {
			t.Errorf("width %d: %q", width, v)
		}
	}
}

// Items that are renamed finish before those that have to be copied.
func TestResultsInAnotherOrder(t *testing.T) {
	m, dir := newTestModel(t, 0)
	a, b, c := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")
	m.clipboard = clipboard{paths: []string{a, b, c}, move: true}
	m.job = &transferJob{srcs: m.clipboard.paths, move: true, start: m.location(), transfer: fakeJob{
		{Src: c, Dst: filepath.Join(dir, "sub", "c")},
		{Src: a, Err: os.ErrPermission},
		{Src: b, Dst: filepath.Join(dir, "sub", "b")},
	}}
	finishJob(t, m)
	if len(m.clipboard.paths) != 1 || m.clipboard.paths[0] != a || !strings.HasPrefix(m.message, "1 failed (a: ") ||
		!strings.HasSuffix(m.message, "moved 2 items") {
		t.Errorf("clipboard %v, msg %q", m.clipboard.paths, m.message)
	}
}

// c and x work while a move is running, and what they pick up must survive it.
func TestPickingUpDuringAMove(t *testing.T) {
	for _, fails := range []bool{false, true} {
		for _, during := range []string{"other", "same", "cleared", "nothing"} {
			m, dir := newTestModel(t, 2)
			a, b := filepath.Join(dir, "file00.txt"), filepath.Join(dir, "file01.txt")
			m.reload("file00.txt")
			m.Update(keys("x"))
			m.navigate(filepath.Join(dir, "sub"), "")
			m.Update(keys("v"))
			result := fs.TransferResult{Src: a, Dst: filepath.Join(dir, "sub", "file00.txt")}
			if fails {
				result = fs.TransferResult{Src: a, Err: os.ErrPermission}
			}
			for !m.job.transfer.Status().Done {
				time.Sleep(time.Millisecond)
			}
			m.job.transfer = fakeJob{result}

			var want []string
			move := false
			switch during {
			case "other":
				m.CurrentPath = dir
				m.marks = map[string]bool{"file01.txt": true}
				m.all = []fs.Entry{{Name: "file01.txt"}}
				m.Update(keys("c"))
				want = []string{b}
			case "same":
				m.CurrentPath = dir
				m.marks = map[string]bool{"file00.txt": true}
				m.all = []fs.Entry{{Name: "file00.txt"}}
				m.Update(keys("x"))
				want, move = []string{a}, true
			case "cleared":
				m.clipboard = clipboard{}
			case "nothing":
				if fails {
					want, move = []string{a}, true
				}
			}
			finishJob(t, m)
			if !slices.Equal(m.clipboard.paths, want) || m.clipboard.move != move {
				t.Errorf("fails %v, %s: clipboard %+v, want %v", fails, during, m.clipboard, want)
			}
		}
	}
}

// Renaming a folder in the meantime doesn't make it another clipboard.
func TestFailedMoveFollowsARenamedFolder(t *testing.T) {
	m, dir := newTestModel(t, 0)
	sub, moved := filepath.Join(dir, "sub"), filepath.Join(dir, "moved")
	os.WriteFile(filepath.Join(sub, "a"), nil, 0644)
	m.navigate(sub, "a")
	m.Update(keys("x"))
	m.job = &transferJob{srcs: m.clipboard.paths, move: true, clip: m.clipboard.id, start: m.location(),
		transfer: fakeJob{{Src: filepath.Join(sub, "a"), Err: os.ErrPermission}}}
	os.Rename(sub, moved)
	m.followRename(sub, moved)
	finishJob(t, m)
	if want := []string{filepath.Join(moved, "a")}; !slices.Equal(m.clipboard.paths, want) || !m.clipboard.move {
		t.Errorf("clipboard %+v, want %v", m.clipboard, want)
	}
}

func TestLongNamesDoNotHideTheReason(t *testing.T) {
	long := strings.Repeat("n", 300)
	for _, key := range []string{"n", "f", "r"} {
		m, _ := newTestModel(t, 1)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		m.reload("file00.txt")
		m.Update(keys(key))
		m.input.set(long)
		press(m, tea.KeyEnter)
		if v := ansi.Strip(m.viewStatus(80)); !m.messageErr || !strings.Contains(v, "name too long: nnn") {
			t.Errorf("%s: status %q", key, v)
		}
	}
}

func TestDeletingVeryManyFoldersIsQuick(t *testing.T) {
	m, dir := newTestModel(t, 0)
	const count = 50_000
	before := make([]fs.Entry, count)
	gone := make([]string, count)
	for i := range before {
		gone[i] = fmt.Sprintf("folder %06d", i)
		before[i] = fs.Entry{Name: gone[i], IsDir: true}
	}
	start := time.Now()
	m.leaveDeleted(filepath.Join(dir, gone[0]), before, gone[:count-1])
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("took %v", took)
	}
	if len(m.Entries) != 1 || selectedName(m) != gone[count-1] {
		t.Errorf("%d left, on %q", len(m.Entries), selectedName(m))
	}
}
