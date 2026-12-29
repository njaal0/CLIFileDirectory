package ui

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

const sizesInterval = 100 * time.Millisecond // how often new sizes are shown

// startSizes is replaced in tests to simulate a slow disk.
var startSizes = func(paths []string) sizer { return fs.StartSizes(paths) }

type sizer interface {
	Status() fs.SizeStatus
	Stop()
}

// folderSizes is what's known about the sizes of folders in the current one.
// They are added up in the background when the user asks for them.
type folderSizes struct {
	shown   bool
	stopped bool                   // the user stopped the counting, so no more is started
	due     bool                   // some folders in the list may still have to be counted
	settled bool                   // nothing is being counted, and the list is sorted accordingly
	sorted  bool                   // every folder has been counted once, so they can be sorted by size
	ticking bool                   // a tick is on its way
	known   map[string]*folderSize // by name
	running []*sizeCount
}

type folderSize struct {
	size    fs.Size
	modTime time.Time  // of the folder when the counting started
	count   *sizeCount // what's counting it now, or nil
	leftOut bool

	// The last size that was counted, or -1. Unlike size it's kept while the
	// folder is counted again, so that the list isn't sorted twice.
	last int64
}

// sizeCount is some folders in dir being counted.
type sizeCount struct {
	sizer sizer
	dir   string
}

type sizesTickMsg struct{}

// ── showing and hiding ──────────────────────────────────────────────────

// toggleSizes shows or hides folder sizes. If the user has stopped the
// counting, it goes on instead.
func (m *Model) toggleSizes() {
	if m.sizes.shown && !m.sizes.stopped {
		m.clearSizes()
		m.resort()
		return
	}
	m.sizes.shown, m.sizes.stopped, m.sizes.due = true, false, true
}

// clearSizes hides folder sizes and stops counting them.
func (m *Model) clearSizes() {
	for _, c := range m.sizes.running {
		c.sizer.Stop()
	}
	m.sizes = folderSizes{ticking: m.sizes.ticking}
}

func (m *Model) countingSizes() bool { return len(m.sizes.running) > 0 }

// stopSizes keeps the sizes that are done.
func (m *Model) stopSizes() {
	for _, f := range m.sizes.known {
		f.count = nil
	}
	m.dropCounts()
	m.sizes.stopped = true
	m.setInfo("stopped adding up · z continues")
}

// dropCounts stops those that no folder needs any more.
func (m *Model) dropCounts() {
	needed := map[*sizeCount]bool{}
	for _, f := range m.sizes.known {
		needed[f.count] = true
	}
	m.sizes.running = slices.DeleteFunc(m.sizes.running, func(c *sizeCount) bool {
		if !needed[c] {
			c.sizer.Stop()
		}
		return !needed[c]
	})
}

// folderSizeText is what the list shows as the size of a folder.
func (m *Model) folderSizeText(e fs.Entry) string {
	if !m.sizes.shown || e.IsSymlink {
		return ""
	}
	f := m.sizes.known[e.Name]
	switch {
	case f != nil && f.leftOut:
		return "–"
	case f != nil && f.size.Done:
		size := fs.FormatSize(f.size.Bytes)
		if f.size.Partial {
			size += "+"
		}
		return size
	case m.sizes.stopped:
		return ""
	}
	return "…"
}

// ── counting ────────────────────────────────────────────────────────────

// syncSizes starts counting folders that lack a size, and sorts the list when
// they're all done.
func (m *Model) syncSizes() tea.Cmd {
	s := &m.sizes
	if s.shown && !s.stopped {
		if s.due {
			s.due = false
			m.countMissing()
		}
		if !m.countingSizes() && !s.settled {
			s.settled, s.sorted = true, true
			m.resort()
		}
	}
	if !m.countingSizes() || s.ticking {
		return nil
	}
	s.ticking = true
	return tea.Tick(sizesInterval, func(time.Time) tea.Msg { return sizesTickMsg{} })
}

// countMissing starts with the folders that are on screen.
func (m *Model) countMissing() {
	s := &m.sizes
	if s.known == nil {
		s.known = map[string]*folderSize{}
	}
	count := &sizeCount{dir: m.CurrentPath}
	var paths []string
	add := func(entries []fs.Entry) {
		for _, e := range entries {
			if !e.IsDir || e.IsSymlink {
				continue
			}
			f := s.known[e.Name]
			if f == nil {
				f = &folderSize{last: -1}
				s.known[e.Name] = f
			}
			if f.size.Done || f.count != nil || f.leftOut {
				continue
			}
			path := filepath.Join(m.CurrentPath, e.Name)
			if f.leftOut = fs.LeftOut(path); f.leftOut {
				continue
			}
			f.count, f.modTime = count, e.ModTime
			paths = append(paths, path)
		}
	}
	first := min(m.ScrollOffset, len(m.Entries))
	add(m.Entries[first:min(first+m.listHeight(), len(m.Entries))])
	add(m.Entries)
	if len(paths) > 0 {
		count.sizer = startSizes(paths)
		s.running = append(s.running, count)
		s.settled = false
	}
}

// sizesProgress takes over the sizes that are done since the last tick.
func (m *Model) sizesProgress() {
	m.sizes.ticking = false
	for _, c := range m.sizes.running {
		status := c.sizer.Status()
		for name, f := range m.sizes.known {
			if size := status.Sizes[filepath.Join(c.dir, name)]; f.count == c && size.Done {
				f.size, f.last, f.count = size, size.Bytes, nil
			}
		}
	}
	m.dropCounts()
}

// ── keeping sizes up to date ────────────────────────────────────────────

// recount makes a size be counted again.
func (f *folderSize) recount() { f.size, f.count = fs.Size{}, nil }

// recountSizes counts everything again, unless the user has stopped it.
func (m *Model) recountSizes() {
	for _, f := range m.sizes.known {
		f.recount()
	}
	m.dropCounts()
	m.sizes.due = true
}

// checkSizes is called when the current folder has been read again. A folder's
// date shows if something was added to it or removed, but not changes deeper
// down.
func (m *Model) checkSizes() {
	if !m.sizes.shown {
		return
	}
	folders := map[string]time.Time{}
	for _, e := range m.all {
		if e.IsDir && !e.IsSymlink {
			folders[e.Name] = e.ModTime
		}
	}
	for name, f := range m.sizes.known {
		if modTime, ok := folders[name]; !ok {
			delete(m.sizes.known, name)
		} else if !f.leftOut && !modTime.Equal(f.modTime) {
			f.recount()
		}
	}
	m.dropCounts()
	m.sizes.due = true
}

// sizesChanged counts folders again that have any of paths in them, at any
// depth. It's for changes made by the app.
func (m *Model) sizesChanged(paths ...string) {
	for _, path := range paths {
		rel, err := filepath.Rel(m.CurrentPath, path)
		if err != nil {
			continue
		}
		name, _, _ := strings.Cut(rel, string(filepath.Separator))
		if f := m.sizes.known[name]; f != nil {
			f.recount()
		}
	}
	m.dropCounts()
	m.sizes.due = true
}

// jobChangedSizes is sizesChanged for what a job has done.
func (m *Model) jobChangedSizes(job *transferJob) {
	var changed []string
	for _, r := range job.status.Results {
		if r.Err != nil && r.Dst == "" {
			continue
		}
		if r.Dst != "" { // it can be unknown where something is in the Trash
			changed = append(changed, r.Dst)
		}
		if job.move || job.trash || job.rename {
			changed = append(changed, r.Src)
		}
	}
	m.sizesChanged(changed...)
}

// follow makes path the current folder after it was renamed.
func (m *Model) follow(path string) {
	if path != m.CurrentPath {
		m.leaveSearch()
		m.CurrentPath = path
		m.recountSizes() // a count can have missed what moved in the middle of it
	}
}

// ── sorting ─────────────────────────────────────────────────────────────

// sortSizes returns the sizes to sort folders by, or nil if they should be
// sorted by name.
func (m *Model) sortSizes() map[string]int64 {
	if !m.sizes.sorted {
		return nil
	}
	sizes := make(map[string]int64, len(m.sizes.known))
	for name, f := range m.sizes.known {
		sizes[name] = f.last
	}
	return sizes
}

// resort sorts the list again when folder sizes have changed. The cursor stays
// on its item, and that stays on the same row if possible.
func (m *Model) resort() {
	if m.sortMode != fs.SortSize {
		return
	}
	e, _ := m.selected()
	m.filterEntries()
	if i := m.indexOf(e.Name); i >= 0 {
		m.ScrollOffset += i - m.SelectedIdx
		m.SelectedIdx = i
	}
	m.clampScroll()
}
