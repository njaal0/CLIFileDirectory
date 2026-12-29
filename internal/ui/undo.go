package ui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

type undoKind int

const (
	undoRename undoKind = iota
	undoMove
	undoTrash
)

// undoStep is an action that can be undone. All its items came from one folder.
// Steps are only kept until the app is closed.
type undoStep struct {
	kind   undoKind
	moves  []fs.Moved
	failed bool // undoing it has been tried, and some items couldn't be moved
}

// remember makes an action available to undo. Moves that can't be undone are
// left out.
func (m *Model) remember(kind undoKind, moves ...fs.Moved) bool {
	step := undoStep{kind: kind}
	for _, move := range moves {
		if move.OK() {
			step.moves = append(step.moves, move)
		}
	}
	if len(step.moves) == 0 {
		return false
	}
	m.undo = append(m.undo, step)
	return true
}

// startUndo asks before undoing, since it can affect a folder that isn't
// showing.
func (m *Model) startUndo() {
	if len(m.undo) == 0 {
		m.setInfo("nothing to undo")
		return
	}
	m.mode = modeConfirmUndo
}

func (m *Model) undoPrompt(width int) string {
	step := m.undo[len(m.undo)-1]
	short := func(s string) string { return ansi.Truncate(s, max(8, width/4), "…") }
	first := step.moves[0]
	what := plural(len(step.moves), "item")
	if len(step.moves) == 1 {
		what = "“" + short(filepath.Base(first.To)) + "”"
		if step.kind == undoTrash { // it may have another name in the Trash
			what = "“" + short(filepath.Base(first.From)) + "”"
		}
	}
	dir := tildify(filepath.Dir(first.From))
	if w := ansi.StringWidth(dir); w > max(8, width/4) {
		dir = ansi.TruncateLeft(dir, w-max(8, width/4)+1, "…")
	}

	switch step.kind {
	case undoRename:
		return fmt.Sprintf("Rename %s back to “%s”?", what, short(filepath.Base(first.From)))
	case undoTrash:
		return fmt.Sprintf("Restore %s to %s?", what, dir)
	}
	return fmt.Sprintf("Move %s back to %s?", what, dir)
}

func (m *Model) updateConfirmUndo(msg tea.KeyMsg) tea.Cmd {
	m.mode = modeNormal
	last := len(m.undo) - 1
	step := m.undo[last]

	switch key := msg.String(); {
	case key == "y" || key == "Y":
		m.clearMessage()
		m.undo = m.undo[:last]
		job := &transferJob{move: true, start: m.location(), undo: &step}
		for _, move := range step.moves {
			job.srcs = append(job.srcs, move.To)
		}
		job.transfer = fs.StartRestore(step.moves)
		m.job = job
		return transferTick()

	case key == "s" && step.failed:
		// Otherwise a step that can't be undone would block the ones before it.
		m.undo = m.undo[:last]
		m.setInfo("skipped · nothing was changed")

	default:
		m.setInfo("undo cancelled")
	}
	return nil
}

func (m *Model) finishUndo(job *transferJob) {
	var restored []string
	var failed []failure
	handled := map[string]bool{} // by where it was before undoing
	here := m.CurrentPath
	for _, r := range job.status.Results {
		if r.Dst != "" {
			handled[r.Src] = true
			restored = append(restored, r.Dst)
			// If we're in a folder that was moved, follow it.
			if rest, ok := strings.CutPrefix(here, r.Src); ok && (rest == "" || rest[0] == filepath.Separator) {
				here = r.Dst + rest
			}
		}
		if r.Err != nil {
			failed = append(failed, failure{filepath.Base(r.Src), r.Err})
		}
	}

	// Keep what wasn't moved back, so it can be tried again.
	left := undoStep{kind: job.undo.kind, failed: len(failed) > 0}
	for _, move := range job.undo.moves {
		if !handled[move.To] {
			left.moves = append(left.moves, move)
		}
	}
	if len(left.moves) > 0 {
		m.undo = append(m.undo, left)
	}

	switch {
	case here != m.CurrentPath:
		selected, _ := m.selected()
		m.loadDir(here, selected.Name, nil)
	case m.mode == modeNormal && m.location() == job.start &&
		len(restored) > 0 && filepath.Dir(restored[0]) == m.CurrentPath:
		m.reveal(filepath.Base(restored[0]))
	default:
		m.reload("")
	}

	msg := "nothing undone"
	if len(restored) > 0 {
		names := make([]string, len(restored))
		for i, path := range restored {
			names[i] = filepath.Base(path)
		}
		dir := tildify(filepath.Dir(restored[0]))
		switch job.undo.kind {
		case undoRename:
			msg = "renamed back to " + names[0]
		case undoTrash:
			msg = "restored " + describe(names) + " to " + dir
		default:
			msg = "moved " + describe(names) + " back to " + dir
		}
	}
	if job.status.Cancelled {
		msg = "stopped · " + msg
	}
	m.report(msg, failed)
}

// findUndo returns the original paths of the moves that brought the file to
// path, if it's still the same file.
func (m *Model) findUndo(path string) map[string]bool {
	from := map[string]bool{}
	for _, step := range m.undo {
		for _, move := range step.moves {
			if move.To == path && move.Matches() {
				from[move.From] = true
			}
		}
	}
	return from
}

// updateUndo makes the moves from findUndo recognize the file at path after
// the user has edited it.
func (m *Model) updateUndo(path string, from map[string]bool) {
	for _, step := range m.undo {
		for i, move := range step.moves {
			if move.To == path && from[move.From] {
				step.moves[i] = move.Updated()
			}
		}
	}
}
