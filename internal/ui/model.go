package ui

import (
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
	"github.com/njaal0/CLIFileDirectory/internal/state"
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
	modeJump
	modeFind
	modeFindText
	modeConfirmUndo
	modeConfirmRename
	modeFixNames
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
	reversed   bool // the sort order is

	message    string
	messageErr bool

	preview  previewState
	goToLine previewLine // set when a match is opened
	git      gitState
	sizes    folderSizes

	back, forward []location

	loadID     int      // identifies the latest load or refresh
	loading    *dirLoad // nil unless a folder is taking a while to load
	task       *task    // nil unless a rename or the like is taking a while
	left       []*task  // tasks the user stopped waiting for that haven't finished
	refreshDue bool     // the current folder should be read again when convenient
	refreshing string   // the folder being refreshed, if any

	store  *state.Store
	places state.Places // as last read from store
	picker picker

	helpOffset int

	marks        map[string]bool // selected items in CurrentPath, by name
	renaming     string          // path of what the rename prompt is about
	deleting     []string        // paths of what the delete prompt is asking about
	deleteCount  deleteCount
	bulk         *bulkRename // what the prompt for renaming several items is about
	badNames     badNames    // what the prompt for editing them again is about
	namesFiles   tempFiles   // names being edited
	clipboard    clipboard
	pickUps      int          // how many times something was put on the clipboard
	job          *transferJob // nil unless something is being copied, moved or deleted
	quitAfterJob bool
	undo         []undoStep // newest last
}

func NewModel(startPath string, store *state.Store) *Model {
	m := &Model{
		CurrentPath: startPath,
		height:      24,
		width:       80,
		store:       store,
	}
	if places, err := store.Load(); err != nil {
		m.setError(err)
	} else {
		m.places = places
	}
	if settings, err := store.LoadSettings(); err != nil {
		m.setError(err)
	} else {
		m.showHidden = settings.ShowHidden
		m.sortMode = fs.ParseSort(settings.Sort)
		m.reversed = settings.SortReversed
	}
	m.loadDir(startPath, "", nil)
	return m
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.syncLoad(), m.syncPreview(), m.syncGit())
}

// listHeight is the number of file rows that fit on screen.
func (m *Model) listHeight() int {
	h := m.height - chromeRows
	if h < 1 {
		return 1
	}
	return h
}

// reload re-reads the current directory, keeping (or moving) the selection.
func (m *Model) reload(selectName string) {
	if selectName == "" {
		if e, ok := m.selected(); ok {
			selectName = e.Name
		}
	}
	m.loadDir(m.CurrentPath, selectName, nil)
}

// filterEntries recomputes Entries from all.
func (m *Model) filterEntries() {
	q := paths.Fold(m.filter)
	visible := make([]fs.Entry, 0, len(m.all))
	for _, e := range m.all {
		if !m.showHidden && e.IsHidden() && !(q != "" && strings.HasPrefix(q, ".")) {
			continue
		}
		if q != "" && !strings.Contains(paths.Fold(e.Name), q) {
			continue
		}
		visible = append(visible, e)
	}
	m.Entries = m.sorted(visible)
	m.sizes.due = true // there can be folders that weren't in the list before
}

// sorted returns entries in the order they're listed in.
func (m *Model) sorted(entries []fs.Entry) []fs.Entry {
	entries = slices.Clone(entries)
	fs.SortFolders(entries, m.sortMode, m.reversed, m.sortSizes())
	return entries
}

// indexOf returns the position of name in Entries, or -1.
func (m *Model) indexOf(name string) int {
	return slices.IndexFunc(m.Entries, func(e fs.Entry) bool { return e.Name == name })
}

// refilter applies a changed filter, sorting or view of hidden files, and
// stays on the same item.
func (m *Model) refilter() { m.refreshVisible(m.location().selected) }

// refreshVisible recomputes Entries, then selects the entry named selectName,
// or the first one.
func (m *Model) refreshVisible(selectName string) {
	m.filterEntries()
	m.invalidatePreview()

	m.SelectedIdx = max(0, m.indexOf(selectName))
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
	m.SelectedIdx, m.ScrollOffset = clampView(m.SelectedIdx, m.ScrollOffset, len(m.Entries), m.listHeight())
}

// clampView keeps sel within n items, and offset so that sel is among the
// rows on screen without leaving blank rows at the end of a long list.
func clampView(sel, offset, n, rows int) (int, int) {
	sel = max(0, min(sel, n-1))
	offset = max(sel-rows+1, min(offset, sel))
	offset = max(0, min(offset, n-rows))
	return sel, offset
}

// saveSettings saves a view preference. If that fails, it still applies until
// the app is closed.
func (m *Model) saveSettings(change func(*state.Settings)) {
	if err := m.store.UpdateSettings(change); err != nil {
		m.setError(err)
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
