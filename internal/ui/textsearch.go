package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

const (
	textLimit    = 5_000
	textPause    = 200 * time.Millisecond // without typing, before a search starts
	textMinQuery = 2                      // characters; enter searches for fewer
)

// startSearch is replaced in tests to simulate a slow search.
var startSearch = func(root, query string, showHidden bool) textSearcher {
	return fs.StartSearch(root, query, showHidden, textLimit, gitIgnored)
}

type textSearcher interface {
	Drain() ([]fs.Match, fs.SearchStatus)
	Stop()
}

// textSearch is the part of the picker that's only used when searching for
// text. Unlike find, it starts over each time the query changes.
type textSearch struct {
	searcher textSearcher // nil until the search has started
	status   fs.SearchStatus
	placeW   int // width of the longest path and line number
}

type textTickMsg struct{ id int }

func (m *Model) startFindText() {
	m.mode = modeFindText
	m.input.set("")
	m.picker = picker{id: m.picker.id + 1}
}

func (m *Model) textTick(delay time.Duration) tea.Cmd {
	id := m.picker.id
	return tea.Tick(delay, func(time.Time) tea.Msg { return textTickMsg{id} })
}

// textTyped drops the results for the old query, and searches for the new one
// after a pause in the typing.
func (m *Model) textTyped() tea.Cmd {
	m.picker.stop()
	m.picker = picker{id: m.picker.id + 1}
	if m.queryTooShort() {
		return nil
	}
	return m.textTick(textPause)
}

func (m *Model) queryTooShort() bool {
	return utf8.RuneCountInString(paths.Compose(m.input.String())) < textMinQuery
}

// searchText starts searching right away.
func (m *Model) searchText() tea.Cmd {
	query := m.input.String()
	if query == "" {
		return nil
	}
	m.picker = picker{id: m.picker.id + 1} // or the pause could start it again
	m.picker.text.searcher = startSearch(m.CurrentPath, query, m.showHidden)
	return m.textTick(findInterval)
}

// textProgress starts the search after a pause, and then adds what it has
// found since the last tick. The results are already in order, so the selected
// one stays where it is.
func (m *Model) textProgress(msg textTickMsg) tea.Cmd {
	p := &m.picker
	if msg.id != p.id || m.mode != modeFindText {
		return nil
	}
	if p.text.searcher == nil {
		return m.searchText()
	}
	found, status := p.text.searcher.Drain()
	p.text.status = status
	for _, f := range found {
		place := fmt.Sprintf("%s:%d", paths.Compose(paths.Printable(f.Rel)), f.Line)
		p.text.placeW = max(p.text.placeW, ansi.StringWidth(place))
		p.matches = append(p.matches, pickMatch{item: len(p.items)})
		p.items = append(p.items, pickItem{
			path: filepath.Join(m.CurrentPath, f.Rel), label: place,
			line: f.Line, text: f.Text, positions: f.Positions,
		})
	}
	if status.Done {
		return nil
	}
	return m.textTick(findInterval)
}

// ── drawing ─────────────────────────────────────────────────────────────

// textSearchHint is shown when there are no results.
func (m *Model) textSearchHint() string {
	p := &m.picker
	switch {
	case m.input.String() == "":
		return "type to search inside files here and in subfolders"
	case p.text.searcher == nil && m.queryTooShort():
		return "type more, or press ↵ to search for one character"
	case !p.text.status.Done:
		return "searching…"
	}
	return "no matches for “" + paths.Printable(m.input.String()) + "”"
}

// textLine draws where a match is, and the line it's in.
func (p *picker) textLine(item pickItem, selected bool, width int) string {
	base, place, hit, prefix := fileStyle, footerStyle, matchStyle, "  "
	if selected {
		base, place, hit, prefix = selectedStyle, selectedStyle, selectedStyle.Underline(true), "▶ "
	}
	prefix = ansi.Truncate(prefix, width, "")
	width -= ansi.StringWidth(prefix)

	placeW := min(p.text.placeW, width*2/5)
	if width < 20 { // too narrow for both
		placeW = width
	}
	line := base.Render(prefix) + renderLabel(item.label, nil, placeW, place, place)
	if textW := width - placeW - 2; textW > 0 {
		line += base.Render("  ") + renderExcerpt(item.text, item.positions, textW, base, hit)
	}
	return line
}

// renderExcerpt draws text exactly width cells wide with the matching runes
// highlighted. If they would end up outside, the start is cut off.
func renderExcerpt(text string, positions []int, width int, base, hit lipgloss.Style) string {
	runes := []rune(text)
	first, end := 0, 0
	if len(positions) > 0 {
		first, end = positions[0], positions[len(positions)-1]+1
	}
	start, cut := 0, ""
	// The last cell can be needed for "…".
	if ansi.StringWidth(text) > width && ansi.StringWidth(string(runes[:end])) > width-1 {
		cut = "…"
		// Most of the room goes after the match, as that's read next.
		before := max(0, width-2-ansi.StringWidth(string(runes[first:end]))) / 3
		for start = first; start > 0 && ansi.StringWidth(string(runes[start-1:first])) <= before; {
			start--
		}
	}
	// The runes in between are the match, as it's never split.
	var b strings.Builder
	b.WriteString(base.Render(cut + string(runes[start:first])))
	b.WriteString(hit.Render(string(runes[first:end])))
	b.WriteString(base.Render(string(runes[end:])))
	out := ansi.Truncate(b.String(), width, "…")
	return out + base.Render(spaces(width-ansi.StringWidth(out)))
}

// textStatus is the left side of the status bar. Notes that don't fit are left
// out, and the most important ones come first.
func (p *picker) textStatus(width int) string {
	status, pos, word := p.text.status, 0, "matches"
	if len(p.matches) > 0 {
		pos = p.sel + 1
	}
	if len(p.matches) == 1 {
		word = "match"
	}
	left := fmt.Sprintf(" %d/%d %s", pos, len(p.matches), word)
	if p.text.searcher == nil {
		return infoStyle.Render(left)
	}

	var notes []string
	add := func(show bool, note string) {
		if show {
			notes = append(notes, note)
		}
	}
	add(!status.Done, "searching…")
	limited := len(p.matches) >= textLimit
	add(status.Truncated && limited, fmt.Sprintf("stopped at %d, type more to narrow it down", textLimit))
	add(status.Truncated && !limited, "too many files, start deeper to search them all")
	add(true, plural(status.Files, "file")+" searched")
	add(status.Large > 0, plural(status.Large, "large file")+" skipped")
	add(status.Online > 0, fmt.Sprintf("%d in iCloud skipped", status.Online))
	add(status.Ignored, "ignored files left out")
	add(status.Unreadable > 0, fmt.Sprintf("%d unreadable", status.Unreadable))
	add(status.Capped > 0, fmt.Sprintf("more matches in %s", plural(status.Capped, "file")))

	info, room := "", width-ansi.StringWidth(left)
	for _, note := range notes {
		if info == "" {
			note = "  " + note
		} else {
			note = " · " + note
		}
		if w := ansi.StringWidth(note); w <= room {
			info += note
			room -= w
		}
	}
	return infoStyle.Render(left) + footerStyle.Render(info)
}
