package ui

// location is a folder and what was selected in it.
type location struct{ path, selected string }

func (m *Model) location() location {
	e, _ := m.selected()
	return location{m.CurrentPath, e.Name}
}

// navigate goes to path like loadDir, and remembers where we were so goBack
// can return there.
func (m *Model) navigate(path, selectName string) bool {
	from := m.location()
	if !m.loadDir(path, selectName) {
		return false
	}
	if path != from.path {
		m.back = append(m.back, from)
		m.forward = nil
	}
	return true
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
	for len(*from) > 0 {
		last := len(*from) - 1
		target := (*from)[last]
		*from = (*from)[:last]
		// Skipping a folder can leave us with the one we're already in.
		if target.path != here.path && m.loadDir(target.path, target.selected) {
			*to = append(*to, here)
			m.clearMessage() // drop errors from skipped locations
			return
		}
	}
}
