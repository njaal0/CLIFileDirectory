package ui

import (
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

type mode int

const (
	modeNormal mode = iota
	modeSearch
	modeNewDir
	modeNewFile
	modeRename
	modeConfirmDelete
	modeHelp
)

// Rows used by everything except the file list: header, two separators,
// status bar and footer.
const chromeRows = 5

type Model struct {
	CurrentPath     string
	ShouldPrintPath bool

	all     []fs.Entry // everything in CurrentPath
	Entries []fs.Entry // what's shown: after hidden/filter/sort

	SelectedIdx  int
	ScrollOffset int
	height       int // terminal rows
	width        int // terminal columns

	mode       mode
	input      textInput
	filter     string
	showHidden bool
	sortMode   fs.SortMode

	message    string
	messageErr bool

	preview previewState
}

func NewModel(startPath string) *Model {
	m := &Model{
		CurrentPath: startPath,
		height:      24,
		width:       80,
	}
	m.loadDir(startPath, "")
	return m
}

func (m *Model) Init() tea.Cmd {
	return m.syncPreview()
}

// listHeight is the number of file rows that fit on screen.
func (m *Model) listHeight() int {
	h := m.height - chromeRows
	if h < 1 {
		return 1
	}
	return h
}

// loadDir switches to path and selects the entry named selectName if present.
// It returns false (leaving the model untouched) if the directory can't be read.
func (m *Model) loadDir(path, selectName string) bool {
	entries, err := fs.ListEntries(path)
	if err != nil {
		m.setError(err)
		return false
	}
	if path != m.CurrentPath {
		m.filter = ""
	}
	m.CurrentPath = path
	m.all = entries
	m.refreshVisible(selectName)
	return true
}

// reload re-reads the current directory, keeping (or moving) the selection.
func (m *Model) reload(selectName string) {
	if selectName == "" {
		if e, ok := m.selected(); ok {
			selectName = e.Name
		}
	}
	m.loadDir(m.CurrentPath, selectName)
}

// refreshVisible recomputes Entries from all, then restores the selection.
func (m *Model) refreshVisible(selectName string) {
	q := strings.ToLower(m.filter)
	visible := make([]fs.Entry, 0, len(m.all))
	for _, e := range m.all {
		if !m.showHidden && e.IsHidden() && !(q != "" && strings.HasPrefix(q, ".")) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Name), q) {
			continue
		}
		visible = append(visible, e)
	}
	fs.Sort(visible, m.sortMode)
	m.Entries = visible
	m.invalidatePreview()

	m.SelectedIdx = 0
	if selectName != "" {
		for i, e := range visible {
			if e.Name == selectName {
				m.SelectedIdx = i
				break
			}
		}
	}
	m.ScrollOffset = 0
	m.clampScroll()
	// Keep the selected row roughly centred when jumping into a long list.
	if m.SelectedIdx >= m.listHeight() {
		m.ScrollOffset = m.SelectedIdx - m.listHeight()/2
		m.clampScroll()
	}
}

func (m *Model) selected() (fs.Entry, bool) {
	if m.SelectedIdx < 0 || m.SelectedIdx >= len(m.Entries) {
		return fs.Entry{}, false
	}
	return m.Entries[m.SelectedIdx], true
}

func (m *Model) selectedPath() string {
	if e, ok := m.selected(); ok {
		return filepath.Join(m.CurrentPath, e.Name)
	}
	return m.CurrentPath
}

func (m *Model) moveSelection(delta int) {
	if len(m.Entries) == 0 {
		return
	}
	m.SelectedIdx += delta
	m.clampScroll()
}

// clampScroll keeps the selection in range and the viewport around it.
func (m *Model) clampScroll() {
	n := len(m.Entries)
	if m.SelectedIdx >= n {
		m.SelectedIdx = n - 1
	}
	if m.SelectedIdx < 0 {
		m.SelectedIdx = 0
	}

	h := m.listHeight()
	if m.SelectedIdx < m.ScrollOffset {
		m.ScrollOffset = m.SelectedIdx
	}
	if m.SelectedIdx >= m.ScrollOffset+h {
		m.ScrollOffset = m.SelectedIdx - h + 1
	}
	maxOffset := n - h
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.ScrollOffset > maxOffset {
		m.ScrollOffset = maxOffset
	}
	if m.ScrollOffset < 0 {
		m.ScrollOffset = 0
	}
}

func (m *Model) setInfo(msg string) {
	m.message, m.messageErr = msg, false
}

func (m *Model) setError(err error) {
	m.message, m.messageErr = err.Error(), true
}

func (m *Model) clearMessage() {
	m.message, m.messageErr = "", false
}
