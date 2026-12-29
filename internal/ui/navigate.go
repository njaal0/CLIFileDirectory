package ui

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
