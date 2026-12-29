package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

const transferInterval = 50 * time.Millisecond // how often progress is shown

// ── selecting ───────────────────────────────────────────────────────────

// toggleMark selects or unselects the current item and moves to the next.
func (m *Model) toggleMark() {
	e, ok := m.selected()
	if !ok {
		return
	}
	if m.marks[e.Name] {
		delete(m.marks, e.Name)
	} else {
		m.mark(e.Name)
	}
	m.moveSelection(1)
}

// toggleMarkAll selects everything in the list, or unselects it if everything
// already is.
func (m *Model) toggleMarkAll() {
	all := true
	for _, e := range m.Entries {
		all = all && m.marks[e.Name]
	}
	for _, e := range m.Entries {
		if all {
			delete(m.marks, e.Name)
		} else {
			m.mark(e.Name)
		}
	}
}

func (m *Model) mark(name string) {
	if m.marks == nil {
		m.marks = map[string]bool{}
	}
	m.marks[name] = true
}

// pruneMarks unselects items that no longer exist.
func (m *Model) pruneMarks() {
	if len(m.marks) == 0 {
		return
	}
	kept := map[string]bool{}
	for _, e := range m.all {
		if m.marks[e.Name] {
			kept[e.Name] = true
		}
	}
	m.marks = kept
}

// targets returns the names of the items an action applies to: the selected
// ones, or the current one if none are selected. Selected items count even if
// a filter hides them.
func (m *Model) targets() []string {
	var out []string
	for _, e := range m.all {
		if m.marks[e.Name] {
			out = append(out, e.Name)
		}
	}
	if e, ok := m.selected(); ok && len(out) == 0 {
		out = append(out, e.Name)
	}
	return out
}

// pathsOf returns the full paths of items in the current folder.
func (m *Model) pathsOf(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = filepath.Join(m.CurrentPath, name)
	}
	return out
}

// describe names a single item and counts several.
func describe(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return plural(len(names), "item")
}

// ── copying and moving ──────────────────────────────────────────────────

// clipboard holds what "v" will paste.
type clipboard struct {
	id    int // tells it apart from later ones, even with the same paths
	paths []string
	move  bool
}

// transferJob is the copy, move, delete, rename or undo in progress.
type transferJob struct {
	transfer interface {
		Status() fs.TransferStatus
		Cancel()
	}
	status fs.TransferStatus
	srcs   []string
	move   bool
	clip   int // id of the clipboard that was pasted
	trash  bool
	before []fs.Entry // for trash: what was in the folder, in the order it was shown
	rename bool       // several items at once
	loadID int        // of the list that was showing, for jobs that rename
	start  location   // where it was started
	undo   *undoStep  // what is being undone, or nil
}

type transferTickMsg struct{}

// progress fits in width by shortening the name, and then leaving out that and
// the sizes.
func (j *transferJob) progress(width int) string {
	verb := "copying"
	if j.move {
		verb = "moving"
	}
	if j.trash {
		verb = "deleting"
	}
	if j.rename {
		verb = "renaming"
	}
	if j.undo != nil {
		verb = "undoing"
	}
	s := j.status
	count := fmt.Sprintf("%s %d/%d", verb, min(len(s.Results)+1, len(j.srcs)), len(j.srcs))
	amount, percent := "", ""
	if s.Bytes > 0 {
		amount = " · " + fs.FormatSize(s.Bytes)
	}
	if s.TotalFinal && s.Total > 0 {
		amount = " · " + fs.FormatSize(s.Bytes) + " of " + fs.FormatSize(s.Total)
		percent = fmt.Sprintf(" · %d%%", s.Bytes*100/s.Total)
	}

	name := paths.Printable(s.Current)
	room := width - ansi.StringWidth(count+" · "+amount+percent)
	switch {
	case name != "" && room >= min(8, ansi.StringWidth(name)):
		return count + " · " + ansi.Truncate(name, room, "…") + amount + percent
	case ansi.StringWidth(count+amount+percent) <= width:
		return count + amount + percent
	}
	return count + percent
}

// pickUp puts the targets on the clipboard.
func (m *Model) pickUp(move bool) {
	names := m.targets()
	if len(names) == 0 {
		return
	}
	m.pickUps++
	m.clipboard = clipboard{id: m.pickUps, paths: m.pathsOf(names), move: move}
	m.marks = nil
	verb := "copy"
	if move {
		verb = "move"
	}
	m.setInfo(fmt.Sprintf("ready to %s %s · v pastes", verb, describe(names)))
}

func (m *Model) paste() tea.Cmd {
	if len(m.clipboard.paths) == 0 {
		m.setInfo("nothing to paste · c copies, x moves")
		return nil
	}
	m.job = &transferJob{
		transfer: fs.StartTransfer(m.clipboard.paths, m.CurrentPath, m.clipboard.move),
		srcs:     m.clipboard.paths,
		move:     m.clipboard.move,
		clip:     m.clipboard.id,
		start:    m.location(),
	}
	return transferTick()
}

func transferTick() tea.Cmd {
	return tea.Tick(transferInterval, func(time.Time) tea.Msg { return transferTickMsg{} })
}

func (m *Model) cancelTransfer() {
	m.job.transfer.Cancel()
	m.setInfo("stopping…")
}

func (m *Model) transferProgress() tea.Cmd {
	if m.job == nil {
		return nil
	}
	m.job.status = m.job.transfer.Status()
	if !m.job.status.Done {
		return transferTick()
	}
	if (m.loading != nil || m.task != nil) && !m.quitAfterJob {
		return transferTick() // finishing reloads the folder, which would get in the way
	}
	job := m.job
	m.job = nil
	m.jobChangedSizes(job)
	switch {
	case job.undo != nil:
		m.finishUndo(job)
	case job.trash:
		m.finishTrash(job)
	case job.rename:
		m.finishBulkRename(job)
	default:
		m.finishTransfer(job)
	}
	if m.quitAfterJob {
		return m.quit()
	}
	return nil
}

func (m *Model) finishTransfer(job *transferJob) {
	var arrived []string
	var moves []fs.Moved
	var failed []failure
	renamed := 0
	landed := map[string]bool{} // by source
	for _, r := range job.status.Results {
		moves = append(moves, r.Moved)
		if r.Dst != "" {
			landed[r.Src] = true
			arrived = append(arrived, filepath.Base(r.Dst))
			if filepath.Base(r.Dst) != filepath.Base(r.Src) {
				renamed++
			}
		}
		if r.Err != nil {
			failed = append(failed, failure{filepath.Base(r.Src), r.Err})
		}
	}

	// After a move, only what hasn't moved can be pasted again. A copy can be
	// pasted any number of times. The user can have picked up something else in
	// the meantime, which is left alone.
	if job.move && m.clipboard.id == job.clip {
		var left []string
		for i, src := range job.srcs {
			if !landed[src] {
				left = append(left, m.clipboard.paths[i]) // it can have been renamed since
			}
		}
		m.clipboard.paths, m.clipboard.move = left, len(left) > 0
	}

	// Show the new item, unless the user has moved on in the meantime.
	if m.mode == modeNormal && m.location() == job.start && len(arrived) > 0 {
		m.reveal(arrived[0])
	} else {
		m.reload("")
	}

	verb := "copied"
	if job.move {
		verb = "moved"
	}
	msg := verb + " " + describe(arrived)
	if len(arrived) == 0 {
		msg = "nothing " + verb
	}
	if renamed > 0 {
		msg += fmt.Sprintf(" · %d renamed, name was taken", renamed)
	}
	if job.status.Cancelled {
		msg = "stopped · " + msg
	}
	if m.remember(undoMove, moves...) {
		msg += " · u undoes"
	}
	m.report(msg, failed)
}

type failure struct {
	name string
	err  error
}

// report shows the outcome of an action on several items. Failures go first,
// as a long message is cut off at the end.
func (m *Model) report(msg string, failed []failure) {
	if len(failed) == 0 {
		m.setInfo(msg)
		return
	}
	m.setError(fmt.Errorf("%d failed (%s: %s) · %s", len(failed), failed[0].name, shortError(failed[0].err), msg))
}

// shortError leaves out the folders in an error's path, which would otherwise
// push the actual reason off the screen.
func shortError(err error) string {
	s := err.Error()
	var pathErr *os.PathError
	var linkErr *os.LinkError
	switch {
	case errors.As(err, &pathErr):
		s = strings.ReplaceAll(s, pathErr.Path, filepath.Base(pathErr.Path))
	case errors.As(err, &linkErr):
		s = strings.ReplaceAll(s, linkErr.Old, filepath.Base(linkErr.Old))
		s = strings.ReplaceAll(s, linkErr.New, filepath.Base(linkErr.New))
	}
	return s
}

// reasonFirst is shortError for a prompt about one item, whose name can be so
// long that it hides what comes after it.
func reasonFirst(err error) string {
	var pathErr *os.PathError
	var linkErr *os.LinkError
	switch {
	case errors.As(err, &pathErr):
		return pathErr.Err.Error() + ": " + filepath.Base(pathErr.Path)
	case errors.As(err, &linkErr):
		return linkErr.Err.Error() + ": " + filepath.Base(linkErr.New)
	}
	return err.Error()
}

// reveal reloads the folder and selects name, making sure it isn't hidden or
// filtered out.
func (m *Model) reveal(name string) {
	if strings.HasPrefix(name, ".") {
		m.showHidden = true
	}
	if !strings.Contains(paths.Fold(name), paths.Fold(m.filter)) {
		m.filter = ""
	}
	m.reload(name)
}

// ── trash ───────────────────────────────────────────────────────────────

// deleteCountLimit keeps counting quick. Beyond it, the exact number hardly
// matters.
const deleteCountLimit = 10_000

// deleteCount is how much is inside the folders that the delete prompt asks
// about. It's counted in the background, and the prompt can be answered first.
type deleteCount struct {
	id       int // identifies the latest prompt; counts for older ones are dropped
	contents fs.Contents
	cancel   context.CancelFunc
}

type deleteCountMsg struct {
	id       int
	contents fs.Contents
}

func (m *Model) startDeleteCount() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.deleteCount = deleteCount{id: m.deleteCount.id + 1, cancel: cancel}

	id, paths := m.deleteCount.id, m.deleting
	return func() tea.Msg {
		return deleteCountMsg{id, fs.CountContents(ctx, paths, deleteCountLimit)}
	}
}

func (m *Model) deleteCounted(msg deleteCountMsg) {
	if msg.id == m.deleteCount.id {
		m.deleteCount.contents = msg.contents
	}
}

// deletePrompt asks about m.deleting. It mentions items that aren't visible,
// and what's inside folders. A long name is shortened to fit in width.
func (m *Model) deletePrompt(width int) string {
	var notes []string
	visible := map[string]bool{}
	for _, e := range m.Entries {
		visible[e.Name] = true
	}
	hidden := 0
	for _, path := range m.deleting {
		if !visible[filepath.Base(path)] {
			hidden++
		}
	}
	if hidden > 0 {
		notes = append(notes, fmt.Sprintf("%d not shown", hidden))
	}
	switch c := m.deleteCount.contents; {
	case c.More:
		notes = append(notes, fmt.Sprintf("%d+ items inside", c.Items))
	case c.Items > 0:
		notes = append(notes, plural(c.Items, "item")+" inside")
	case c.Folders > 0 && len(m.deleting) == 1:
		notes = append(notes, "empty")
	}

	rest := " to Trash?"
	if len(notes) > 0 {
		rest = " (" + strings.Join(notes, ", ") + ")" + rest
	}
	if len(m.deleting) > 1 {
		return "Move " + plural(len(m.deleting), "item") + rest
	}
	room := max(8, width-ansi.StringWidth("Move “”"+rest))
	return "Move “" + ansi.Truncate(filepath.Base(m.deleting[0]), room, "…") + "”" + rest
}
