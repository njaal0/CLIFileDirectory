package ui

import (
	"fmt"
	"path/filepath"
	"slices"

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
		if len(step.moves) > 1 {
			return fmt.Sprintf("Rename %s back to what they were called?", what)
		}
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
		if step.kind == undoRename {
			m.trackRenames(job)
			job.transfer = fs.StartRestoreNames(step.moves)
		} else {
			job.transfer = fs.StartRestore(step.moves)
		}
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
	stuck := map[string]string{} // temporary names, by the same
	moved := map[string]string{} // where each is now, by the same
	for _, r := range job.status.Results {
		if r.Dst != "" {
			moved[r.Src] = r.Dst
			if job.undo.kind == undoRename && r.Err != nil {
				stuck[r.Src] = r.Dst
				// Goes first, since the user has to know about it.
				failed = append([]failure{{filepath.Base(r.Src), r.Err}}, failed...)
				continue
			}
			handled[r.Src] = true
			restored = append(restored, r.Dst)
		}
		if r.Err != nil {
			failed = append(failed, failure{filepath.Base(r.Src), r.Err})
		}
	}

	// Keep what wasn't moved back, so it can be tried again.
	left := undoStep{kind: job.undo.kind, failed: len(failed) > 0}
	for _, move := range job.undo.moves {
		if !handled[move.To] {
			if temporary, ok := stuck[move.To]; ok {
				move.To = temporary
			}
			left.moves = append(left.moves, move)
		}
	}
	if len(left.moves) > 0 {
		m.undo = append(m.undo, left)
	}

	cursor, followed := "", false
	if job.undo.kind == undoRename {
		cursor, followed = m.followRenames(job, moved)
	}
	// Not waiting for the disk first means that we never stay in a folder
	// that's gone, even if the user stops the load.
	m.follow(afterRenames(m.CurrentPath, moved))
	switch {
	case followed && m.mode == modeNormal:
		m.reveal(cursor)
	case job.undo.kind == undoRename && len(job.undo.moves) > 1:
		m.reload(cursor)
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
			if len(names) > 1 {
				msg = "renamed " + describe(names) + " back"
			}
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

// undoMoves returns a copy of the moves in each step, newest first.
func (m *Model) undoMoves() [][]fs.Moved {
	var out [][]fs.Moved
	for _, step := range slices.Backward(m.undo) {
		out = append(out, slices.Clone(step.moves))
	}
	return out
}

// findUndo returns those of the moves in steps, from undoMoves, that were of
// the file that's now at path. It reads the disk.
//
// The file is followed back to where it was before each step. Looking only for
// the same file isn't enough, since a hard link to it has moves of its own.
func findUndo(steps [][]fs.Moved, path string) []fs.Moved {
	var same []fs.Moved
	was := path
	for _, moves := range steps {
		for _, move := range moves {
			rest, ok := inside(was, move.To)
			now := move
			now.To = path
			if !ok || rest == "" && !now.Matches() {
				continue
			}
			if rest == "" { // otherwise it's a folder that the file was in
				same = append(same, move)
			}
			was = move.From + rest
			break
		}
	}
	return same
}

// updateMoves makes the moves from findUndo recognize the file at path after
// the user has edited it. It reads the disk, and returns the new moves by the
// old ones.
func updateMoves(moves []fs.Moved, path string) map[fs.Moved]fs.Moved {
	updated := map[fs.Moved]fs.Moved{}
	for _, move := range moves {
		now := move
		now.To = path // it can have been moved again since this move
		now = now.Updated()
		now.To = move.To
		updated[move] = now
	}
	return updated
}

// updateUndo replaces moves with those from updateMoves. Two moves are never
// equal, even if their paths are, since each has its own record of the file.
func (m *Model) updateUndo(updated map[fs.Moved]fs.Moved) {
	for _, step := range m.undo {
		for i, move := range step.moves {
			if now, ok := updated[move]; ok {
				step.moves[i] = now
			}
		}
	}
}
