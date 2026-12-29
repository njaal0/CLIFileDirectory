package ui

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/highlight"
)

const (
	previewMaxLines  = 2000
	previewMaxColumn = 500 // longer lines, as in minified files, are cut off
	previewScroll    = 5   // lines at a time
	// How long highlighting may take before we settle for plain text.
	highlightTimeout = 3 * time.Second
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
	kind      previewKind
	lines     []string           // previewText
	spans     [][]highlight.Span // lines with highlighting, or nil
	truncated bool               // there's more than what's in lines
	entries   []fs.Entry         // previewDir
	err       string
}

// previewState tracks the preview of the selected entry. Files are read in a
// tea.Cmd, never while drawing, so a slow disk can't freeze the UI.
type previewState struct {
	id   int    // identifies the latest request; older results are dropped
	path string // what data shows, or will show once loaded
	data preview
	slow bool // the current load is taking a while

	offset int                // how far it's scrolled
	line   int                // marked, from 1, or 0
	cancel context.CancelFunc // stops highlighting
}

// previewLine is a line to show once the preview of path has loaded.
type previewLine struct {
	path string
	line int
}

type previewHighlightedMsg struct {
	id    int
	spans [][]highlight.Span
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
		m.goToLine = previewLine{}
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
	if m.goToLine.path != path {
		m.goToLine = previewLine{}
	}

	// Copy what the load needs: it runs outside the update loop and must not
	// touch the model.
	id, isDir, showHidden, sortMode, reversed := m.preview.id, e.IsDir, m.showHidden, m.sortMode, m.reversed
	return tea.Batch(
		func() tea.Msg {
			return previewLoadedMsg{id, loadPreview(path, isDir, showHidden, sortMode, reversed)}
		},
		tea.Tick(previewSlowAfter, func(time.Time) tea.Msg { return previewSlowMsg{id} }),
	)
}

// previewLoaded shows a loaded preview. Text is shown right away and then
// highlighted, which can take a moment.
func (m *Model) previewLoaded(msg previewLoadedMsg) tea.Cmd {
	if msg.id != m.preview.id {
		return nil
	}
	m.preview.data = msg.data
	line := m.goToLine.line
	m.goToLine = previewLine{}
	if msg.data.kind != previewText {
		return nil
	}
	if line > 0 {
		m.preview.line = line
		m.scrollPreview(line - 1 - m.previewRows()/3) // with some of what's before it
	}
	ctx, cancel := context.WithTimeout(context.Background(), highlightTimeout)
	m.preview.cancel = cancel
	name, lines := filepath.Base(m.preview.path), msg.data.lines
	return func() tea.Msg {
		defer cancel()
		return previewHighlightedMsg{msg.id, highlight.Lines(ctx, name, lines)}
	}
}

func (m *Model) previewHighlighted(msg previewHighlightedMsg) {
	if msg.id == m.preview.id {
		m.preview.data.spans = msg.spans
	}
}

// previewLen is the number of lines that can be scrolled through.
func (p preview) previewLen() int {
	if p.kind == previewDir {
		return len(p.entries)
	}
	return len(p.lines)
}

// previewRows is the room for content, below the name, details and a blank
// line.
func (m *Model) previewRows() int { return max(1, m.listHeight()-3) }

func (m *Model) scrollPreview(delta int) {
	m.preview.offset = m.previewOffset(m.preview.offset + delta)
}

// previewOffset limits offset to what can be scrolled to right now.
func (m *Model) previewOffset(offset int) int {
	return max(0, min(offset, m.preview.data.previewLen()-m.previewRows()))
}

func (m *Model) previewSlow(msg previewSlowMsg) {
	if msg.id == m.preview.id {
		m.preview.slow = true
	}
}

// invalidatePreview drops the current preview and any load in progress, so
// the next syncPreview reads it again.
func (m *Model) invalidatePreview() {
	if m.preview.cancel != nil {
		m.preview.cancel()
	}
	m.preview = previewState{id: m.preview.id + 1}
}

func loadPreview(path string, isDir, showHidden bool, sortMode fs.SortMode, reversed bool) preview {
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
		fs.Sort(visible, sortMode, reversed)
		return preview{kind: previewDir, entries: visible}
	}

	lines, truncated, err := fs.ReadPreview(path, previewMaxLines)
	for i, line := range lines {
		if len(line) > previewMaxColumn { // in bytes, so a quick first check
			if r := []rune(line); len(r) > previewMaxColumn {
				lines[i] = string(r[:previewMaxColumn])
			}
		}
	}
	switch {
	case err == nil:
		return preview{kind: previewText, lines: lines, truncated: truncated}
	case errors.Is(err, fs.ErrBinary):
		return preview{kind: previewBinary}
	case errors.Is(err, fs.ErrNotRegular):
		return preview{kind: previewSpecial}
	default:
		return preview{kind: previewError, err: "can't read file"}
	}
}
