package ui

import (
	"path/filepath"
	"time"

	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

const previewMaxLines = 200

type previewKind int

const (
	previewNone previewKind = iota
	previewDir
	previewText
	previewBinary
	previewError
)

type preview struct {
	kind    previewKind
	lines   []string   // previewText
	entries []fs.Entry // previewDir
	err     string
}

// previewCache holds the preview for the most recently selected entry so we
// only hit the disk when the selection (or the file) changes.
type previewCache struct {
	path    string
	modTime time.Time
	data    preview
}

func (m *Model) currentPreview() preview {
	e, ok := m.selected()
	if !ok {
		return preview{}
	}
	path := filepath.Join(m.CurrentPath, e.Name)
	if m.preview.path == path && m.preview.modTime.Equal(e.ModTime) {
		return m.preview.data
	}

	var p preview
	if e.IsDir {
		entries, err := fs.ListEntries(path)
		if err != nil {
			p = preview{kind: previewError, err: "can't read folder"}
		} else {
			visible := entries[:0]
			for _, c := range entries {
				if m.showHidden || !c.IsHidden() {
					visible = append(visible, c)
				}
			}
			fs.Sort(visible, m.sortMode)
			p = preview{kind: previewDir, entries: visible}
		}
	} else if lines, ok := fs.ReadPreview(path, previewMaxLines); ok {
		p = preview{kind: previewText, lines: lines}
	} else {
		p = preview{kind: previewBinary}
	}

	m.preview = previewCache{path: path, modTime: e.ModTime, data: p}
	return p
}

// invalidatePreview forces the next render to re-read the preview, e.g.
// after toggling hidden files or changing the sort order.
func (m *Model) invalidatePreview() {
	m.preview = previewCache{}
}
