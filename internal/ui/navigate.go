package ui

import (
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// location is a folder and what was selected in it.
type location struct{ path, selected string }

func (m *Model) location() location {
	e, _ := m.selected()
	return location{m.CurrentPath, e.Name}
}

// navigate goes to path like loadDir, and remembers where we were so goBack
// can return there.
func (m *Model) navigate(path, selectName string) { m.navigateThen(path, selectName, nil) }

func (m *Model) navigateThen(path, selectName string, then func(ok bool)) {
	from := m.location()
	m.loadDir(path, selectName, func(ok bool) {
		if ok && path != from.path {
			m.back = append(m.back, from)
			m.forward = nil
		}
		if then != nil {
			then(ok)
		}
	})
}

func (m *Model) goBack()    { m.retrace(&m.back, &m.forward, "nothing to go back to") }
func (m *Model) goForward() { m.retrace(&m.forward, &m.back, "nothing to go forward to") }

// retrace goes to the newest location in from and adds the current one to to.
// Locations that can't be opened, such as deleted folders, are skipped.
func (m *Model) retrace(from, to *[]location, empty string) {
	if len(*from) == 0 {
		m.setInfo(empty)
		return
	}
	here := m.location()
	var next func()
	next = func() {
		// Skipping a folder can leave us with the one we're already in.
		for len(*from) > 0 && (*from)[len(*from)-1].path == here.path {
			*from = (*from)[:len(*from)-1]
		}
		if len(*from) == 0 {
			return
		}
		target := (*from)[len(*from)-1]
		m.loadDir(target.path, target.selected, func(ok bool) {
			// Not removed until now, so that it's kept if the load is stopped.
			*from = (*from)[:len(*from)-1]
			if !ok {
				next()
				return
			}
			*to = append(*to, here)
			m.clearMessage() // drop errors from skipped locations
		})
	}
	next()
}

// inside reports whether path is dir or below it, and what comes after dir.
func inside(path, dir string) (rest string, ok bool) {
	rest, ok = strings.CutPrefix(path, dir)
	return rest, ok && (rest == "" || rest[0] == filepath.Separator)
}

// followRename keeps us in the same folder after it, or one above it, was
// renamed. What's in it is the same, so nothing else changes on screen. What
// prompts and the clipboard are about is followed too.
func (m *Model) followRename(from, to string) tea.Cmd {
	renamed := map[string]string{from: to}
	m.follow(afterRenames(m.CurrentPath, renamed))
	m.renaming = afterRenames(m.renaming, renamed)
	m.clipboard.paths = allAfterRenames(m.clipboard.paths, renamed)
	if load := m.loading; load != nil {
		if rest, ok := inside(load.path, from); ok {
			m.loadDir(to+rest, load.selectName, load.then)
		}
	}
	if deleting := allAfterRenames(m.deleting, renamed); !slices.Equal(deleting, m.deleting) {
		m.deleting = deleting
		if m.mode == modeConfirmDelete { // the count was of the old place
			m.deleteCount.cancel()
			return m.startDeleteCount()
		}
	}
	return nil
}
