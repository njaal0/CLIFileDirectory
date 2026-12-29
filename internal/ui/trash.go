package ui

import (
	"path/filepath"
	"slices"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

// moveToTrash is replaced in tests to simulate a slow disk.
var moveToTrash = fs.MoveToTrash

// trashing moves items to the Trash in the background, one at a time.
type trashing struct {
	done chan struct{} // closed when it's finished

	mu        sync.Mutex
	cancelled bool
	status    fs.TransferStatus
}

func startTrash(paths []string) *trashing {
	t := &trashing{done: make(chan struct{})}
	go t.run(paths, moveToTrash)
	return t
}

// Cancel stops before the next item.
func (t *trashing) Cancel() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cancelled = true
}

func (t *trashing) Status() fs.TransferStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.status
	s.Results = append([]fs.TransferResult(nil), s.Results...)
	return s
}

func (t *trashing) run(paths []string, trash func(string) (fs.Moved, error)) {
	defer close(t.done)
	for _, path := range paths {
		if !t.next(path) {
			break
		}
		moved, err := trash(path)
		t.mu.Lock()
		t.status.Results = append(t.status.Results, fs.TransferResult{Src: path, Dst: moved.To, Err: err, Moved: moved})
		t.mu.Unlock()
	}
	t.mu.Lock()
	t.status.Done = true
	t.mu.Unlock()
}

// next reports whether to go on with path.
func (t *trashing) next(path string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancelled {
		t.status.Cancelled = true
		return false
	}
	t.status.Current = filepath.Base(path)
	return true
}

// trash moves m.deleting to the Trash. Like loadDir, it has usually finished
// when it returns, but not if the disk is slow or there are many items.
func (m *Model) trash() tea.Cmd {
	m.clearMessage()
	t := startTrash(m.deleting)
	m.job = &transferJob{transfer: t, srcs: m.deleting, trash: true, before: m.sorted(m.all)}

	timeout := time.NewTimer(loadPatience)
	defer timeout.Stop()
	select {
	case <-t.done:
	case <-timeout.C:
	}
	return m.transferProgress()
}

func (m *Model) finishTrash(job *transferJob) {
	var done []string
	var moves []fs.Moved
	var failed []failure
	deleted := "" // the folder we're in, or one above it, if that was deleted
	for _, r := range job.status.Results {
		name := filepath.Base(r.Src)
		if r.Err != nil {
			failed = append(failed, failure{name, r.Err})
		} else {
			done = append(done, name)
			moves = append(moves, r.Moved)
			if _, ok := inside(m.CurrentPath, r.Src); ok {
				deleted = r.Src
			}
		}
	}

	if deleted != "" {
		switch m.mode { // these are about the folder that's gone
		case modeSearch, modeNewDir, modeNewFile:
			m.mode = modeNormal
		}
		m.leaveDeleted(deleted, job.before, done)
	}
	m.reload("")

	msg := "moved " + describe(done) + " to Trash"
	if len(done) == 0 {
		msg = "nothing moved to Trash"
	}
	if job.status.Cancelled {
		msg = "stopped · " + msg
	}
	if m.remember(undoTrash, moves...) {
		msg += " · u undoes"
	}
	m.report(msg, failed)
}

// leaveDeleted goes to the folder that deleted was in, and selects what came
// after it there. before is what was in that folder, and gone are the names of
// everything deleted from it. Not reading the disk first means that we never
// stay in a folder that's gone, even if the user stops the load.
func (m *Model) leaveDeleted(deleted string, before []fs.Entry, gone []string) {
	isGone := make(map[string]bool, len(gone)) // there can be very many
	for _, name := range gone {
		isGone[name] = true
	}
	left := slices.DeleteFunc(slices.Clone(before), func(e fs.Entry) bool { return isGone[e.Name] })
	m.show(filepath.Dir(deleted), left, "")
	i := slices.IndexFunc(before, func(e fs.Entry) bool { return e.Name == filepath.Base(deleted) })
	m.refreshVisible(nearest(before, max(0, i), m.Entries))
}
