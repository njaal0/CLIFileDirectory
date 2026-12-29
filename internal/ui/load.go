package ui

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/git"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

// loadPatience is how long the app waits for a folder before it carries on
// without it. Nearly all folders are read well within this. Waiting for them
// avoids flicker, and lets keys typed in quick succession do what they should.
var loadPatience = 100 * time.Millisecond

// listEntries is replaced in tests to simulate a slow disk.
var listEntries = fs.ListEntries

// ── opening folders ─────────────────────────────────────────────────────

// dirLoad is a folder being read in the background, so that a disk that has
// stopped responding can't freeze the app.
type dirLoad struct {
	id         int
	path       string
	selectName string
	then       func(ok bool)
	result     chan dirResult
	awaited    bool // a command is waiting for the result
}

type dirResult struct {
	entries []fs.Entry
	err     error
}

type dirLoadedMsg struct {
	id     int
	result dirResult
}

func readDir(path string) chan dirResult {
	result := make(chan dirResult, 1) // has room, so an abandoned read can end
	list := listEntries
	go func() {
		entries, err := list(path)
		result <- dirResult{entries, err}
	}()
	return result
}

// loadDir switches to path and selects the entry named selectName if present.
// If the folder can't be read, the one we're in stays.
//
// This has usually happened when loadDir returns, but not if the disk is slow.
// What depends on it goes in then, which can be nil. It isn't called if the
// user stops the load.
func (m *Model) loadDir(path, selectName string, then func(ok bool)) {
	m.loadID++
	load := &dirLoad{id: m.loadID, path: path, selectName: selectName, then: then, result: readDir(path)}
	m.loading = load

	timeout := time.NewTimer(loadPatience)
	defer timeout.Stop()
	select {
	case result := <-load.result:
		m.finishLoad(result)
	case <-timeout.C: // syncLoad takes over
	}
}

// syncLoad waits in the background for a load that is taking a while.
func (m *Model) syncLoad() tea.Cmd {
	load := m.loading
	if load == nil || load.awaited {
		return nil
	}
	load.awaited = true
	return func() tea.Msg { return dirLoadedMsg{load.id, <-load.result} }
}

func (m *Model) dirLoaded(msg dirLoadedMsg) {
	if m.loading != nil && msg.id == m.loading.id {
		m.finishLoad(msg.result)
	}
}

func (m *Model) finishLoad(result dirResult) {
	load := m.loading
	m.loading = nil
	if result.err != nil {
		m.setError(result.err)
	} else {
		if selected, _ := m.selected(); load.path == m.CurrentPath && load.selectName == selected.Name {
			load.selectName = nearest(m.Entries, m.SelectedIdx, result.entries)
		}
		m.show(load.path, result.entries, load.selectName)
	}
	if load.then != nil {
		load.then(result.err == nil)
	}
}

// show lists entries as what's in path, which becomes the current folder.
func (m *Model) show(path string, entries []fs.Entry, selectName string) {
	if path != m.CurrentPath {
		m.leaveSearch()
		m.filter = ""
		m.marks = nil
		m.git.status = git.Status{}
		m.clearSizes()
	}
	m.git.stale = true
	m.CurrentPath = path
	m.all = entries
	m.pruneMarks()
	m.checkSizes()
	m.refreshVisible(selectName)
}

// nearest returns the name of list[i] if it's still among entries. If not, it
// returns the closest one after it that is, or else the closest before it.
func nearest(list []fs.Entry, i int, entries []fs.Entry) string {
	exists := make(map[string]bool, len(entries))
	for _, e := range entries {
		exists[e.Name] = true
	}
	for j := i; j < len(list); j++ {
		if exists[list[j].Name] {
			return list[j].Name
		}
	}
	for j := min(i, len(list)) - 1; j >= 0; j-- {
		if exists[list[j].Name] {
			return list[j].Name
		}
	}
	return ""
}

// updateLoading handles keys during a slow load. Most are ignored, since they
// could be meant for the folder that isn't there yet.
func (m *Model) updateLoading(msg tea.KeyMsg) {
	if msg.Type != tea.KeyEsc {
		return
	}
	load := m.loading
	m.loading = nil
	m.setInfo("stopped loading " + tildify(load.path))
	if load.path == m.CurrentPath {
		// The list is outdated, so keep trying without holding up the user.
		m.refilter()
		m.refreshDue = true
	}
}

func (l *dirLoad) progress() string {
	return "loading " + paths.Display(l.path) + "… · esc stops"
}

// ── refreshing ──────────────────────────────────────────────────────────

type dirRefreshedMsg struct {
	id     int
	path   string
	result dirResult
}

// syncRefresh reads the current folder again if that's due, without getting
// in the way. It waits for prompts to be answered, since they can be about the
// current item.
func (m *Model) syncRefresh() tea.Cmd {
	if !m.refreshDue || m.mode != modeNormal || m.loading != nil {
		return nil
	}
	if m.job != nil && m.job.renames() {
		return nil // half-done renames would make the selection wrong
	}
	if m.refreshing == m.CurrentPath {
		return nil // one at a time, so they don't pile up on a disk that doesn't respond
	}
	m.refreshDue = false
	m.refreshing = m.CurrentPath
	m.loadID++
	id, path, result := m.loadID, m.CurrentPath, readDir(m.CurrentPath)
	return func() tea.Msg { return dirRefreshedMsg{id, path, <-result} }
}

func (m *Model) dirRefreshed(msg dirRefreshedMsg) {
	if m.refreshing == msg.path {
		m.refreshing = ""
	}
	if msg.id != m.loadID || msg.path != m.CurrentPath {
		return // the folder has been loaded since, or we've left it
	}
	if m.mode != modeNormal {
		m.refreshDue = true
		return
	}
	if msg.result.err != nil {
		m.setError(msg.result.err)
		return
	}
	m.git.stale = true // can change without the files here changing
	if slices.EqualFunc(m.all, msg.result.entries, sameEntry) {
		return
	}

	// Unlike when loading, keep the view as it is as far as possible.
	before, _ := m.selected()
	name := nearest(m.Entries, m.SelectedIdx, msg.result.entries)
	m.all = msg.result.entries
	m.pruneMarks()
	m.checkSizes()
	m.filterEntries()
	if i := m.indexOf(name); i >= 0 {
		m.SelectedIdx = i
	}
	m.clampScroll()
	if after, _ := m.selected(); !sameEntry(before, after) {
		m.invalidatePreview()
	}
}

func sameEntry(a, b fs.Entry) bool {
	sameTime := a.ModTime.Equal(b.ModTime)
	a.ModTime, b.ModTime = time.Time{}, time.Time{}
	return sameTime && a == b
}
