package ui

import (
	"errors"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

const (
	previewMaxLines = 200
	// How long a load may take before "loading…" appears. Most finish well
	// within this, and showing it right away would flicker while scrolling.
	previewSlowAfter = 150 * time.Millisecond
)

type previewKind int

const (
	previewNone previewKind = iota // nothing selected, or still loading
	previewDir
	previewText
	previewBinary
	previewSpecial // pipe, socket or device
	previewError
)

type preview struct {
	kind    previewKind
	lines   []string   // previewText
	entries []fs.Entry // previewDir
	err     string
}

// previewState tracks the preview of the selected entry. Files are read in a
// tea.Cmd, never while drawing, so a slow disk can't freeze the UI.
type previewState struct {
	id   int    // identifies the latest request; older results are dropped
	path string // what data shows, or will show once loaded
	data preview
	slow bool // the current load is taking a while
}

type previewLoadedMsg struct {
	id   int
	data preview
}

type previewSlowMsg struct{ id int }

// previewFits reports whether the terminal is wide enough for the preview.
func (m *Model) previewFits() bool {
	return m.width >= minPreviewWidth
}

// syncPreview starts loading the selected entry's preview. It returns nil if
// that preview is already loaded or loading, or if the pane isn't shown.
func (m *Model) syncPreview() tea.Cmd {
	e, ok := m.selected()
	if !ok || !m.previewFits() {
		if m.preview.path != "" {
			m.invalidatePreview()
		}
		return nil
	}
	path := filepath.Join(m.CurrentPath, e.Name)
	if m.preview.path == path {
		return nil
	}

	m.invalidatePreview()
	m.preview.path = path

	// Copy what the load needs: it runs outside the update loop and must not
	// touch the model.
	id, isDir, showHidden, sortMode := m.preview.id, e.IsDir, m.showHidden, m.sortMode
	return tea.Batch(
		func() tea.Msg {
			return previewLoadedMsg{id, loadPreview(path, isDir, showHidden, sortMode)}
		},
		tea.Tick(previewSlowAfter, func(time.Time) tea.Msg { return previewSlowMsg{id} }),
	)
}

func (m *Model) previewLoaded(msg previewLoadedMsg) {
	if msg.id == m.preview.id {
		m.preview.data = msg.data
	}
}

func (m *Model) previewSlow(msg previewSlowMsg) {
	if msg.id == m.preview.id {
		m.preview.slow = true
	}
}

// invalidatePreview drops the current preview and any load in progress, so
// the next syncPreview reads it again.
func (m *Model) invalidatePreview() {
	m.preview = previewState{id: m.preview.id + 1}
}

func loadPreview(path string, isDir, showHidden bool, sortMode fs.SortMode) preview {
	if isDir {
		entries, err := fs.ListEntries(path)
		if err != nil {
			return preview{kind: previewError, err: "can't read folder"}
		}
		visible := entries[:0]
		for _, c := range entries {
			if showHidden || !c.IsHidden() {
				visible = append(visible, c)
			}
		}
		fs.Sort(visible, sortMode)
		return preview{kind: previewDir, entries: visible}
	}

	lines, err := fs.ReadPreview(path, previewMaxLines)
	switch {
	case err == nil:
		return preview{kind: previewText, lines: lines}
	case errors.Is(err, fs.ErrBinary):
		return preview{kind: previewBinary}
	case errors.Is(err, fs.ErrNotRegular):
		return preview{kind: previewSpecial}
	default:
		return preview{kind: previewError, err: "can't read file"}
	}
}
