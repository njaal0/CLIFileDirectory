package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/fuzzy"
	"github.com/njaal0/CLIFileDirectory/internal/git"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

const (
	findLimit    = 50_000
	findInterval = 100 * time.Millisecond // how often new results are shown
)

// picker is the searchable list behind "jump" (saved folders), "find"
// (everything below the current folder) and the search for text in files.
type picker struct {
	items   []pickItem
	matches []pickMatch
	sel     int
	offset  int

	id int // identifies the latest search; messages from older ones are dropped

	// Only used by find.
	finder *fs.Finder
	status fs.FindStatus

	text textSearch
}

type pickItem struct {
	path       string
	label      string // what's shown and searched
	folded     []rune
	isDir      bool
	bookmarked bool

	// Only used by the search for text.
	line      int
	text      string
	positions []int // matching runes in text
}

type pickMatch struct {
	item      int // index into items
	score     int
	positions []int // matching runes in the label
}

type findTickMsg struct{ id int }

func newPickItem(path, label string, isDir bool) pickItem {
	label = paths.Compose(paths.Printable(label))
	return pickItem{path: path, label: label, folded: fuzzy.Fold(label), isDir: isDir}
}

func (m *Model) picking() bool { return m.mode == modeJump || m.searching() }

// searching reports whether the list is about what's below the current folder.
func (m *Model) searching() bool { return m.mode == modeFind || m.mode == modeFindText }

// ── opening and closing ─────────────────────────────────────────────────

func (m *Model) startJump() {
	places, err := m.store.Load() // another terminal may have changed it
	if err != nil {
		m.setError(err)
		return
	}
	m.places = places
	m.mode = modeJump
	m.input.set("")
	m.picker = picker{id: m.picker.id + 1}
	m.loadJumpItems()
}

func (m *Model) loadJumpItems() {
	m.picker.items = nil
	for _, path := range m.places.Ranked(time.Now()) {
		if path == m.CurrentPath {
			continue
		}
		item := newPickItem(path, tildify(path), true)
		item.bookmarked = m.places.IsBookmarked(path)
		m.picker.items = append(m.picker.items, item)
	}
	m.filterPicker()
}

func (m *Model) startFind() tea.Cmd {
	m.mode = modeFind
	m.input.set("")
	m.picker = picker{
		id:     m.picker.id + 1,
		finder: fs.StartFind(m.CurrentPath, m.showHidden, findLimit, gitIgnored),
	}
	return m.findTick()
}

// gitIgnored returns what git ignores below dir. If git can't tell, for
// instance because it isn't installed, everything is searched.
//
// The home folder can be a repository for config files that ignores everything
// else, which is just what people look for there.
func gitIgnored(ctx context.Context, dir string) map[string]bool {
	if isHome(dir) {
		return nil
	}
	ignored, err := git.Ignored(ctx, dir)
	if err != nil {
		return nil
	}
	return ignored
}

// isHome compares the folders themselves, since one can have several spellings.
func isHome(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	a, errA := os.Stat(home)
	b, errB := os.Stat(dir)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

func (m *Model) findTick() tea.Cmd {
	id := m.picker.id
	return tea.Tick(findInterval, func(time.Time) tea.Msg { return findTickMsg{id} })
}

func (m *Model) closePicker() {
	m.picker.stop()
	m.picker = picker{id: m.picker.id + 1}
	m.mode = modeNormal
}

// stop ends a search that's still running.
func (p *picker) stop() {
	if p.finder != nil {
		p.finder.Stop()
	}
	if p.text.searcher != nil {
		p.text.searcher.Stop()
	}
}

// leaveSearch closes a search when the current folder changes, since what it
// has found is in the old place.
func (m *Model) leaveSearch() {
	if m.searching() {
		m.closePicker()
	}
}

// ── updating ────────────────────────────────────────────────────────────

// findProgress adds what the search has found since the last tick.
func (m *Model) findProgress(msg findTickMsg) tea.Cmd {
	p := &m.picker
	if msg.id != p.id || p.finder == nil {
		return nil
	}
	found, status := p.finder.Drain()
	p.status = status
	if len(found) > 0 {
		first := len(p.items)
		for _, f := range found {
			p.items = append(p.items, newPickItem(filepath.Join(m.CurrentPath, f.Rel), f.Rel, f.IsDir))
		}
		// Unless the user is on the top result, stay on the same item while
		// better matches appear around it.
		keep := -1
		if p.sel > 0 {
			keep = p.matches[p.sel].item
		}
		m.matchPicker(first)
		for i, match := range p.matches {
			if match.item == keep {
				p.sel = i
				break
			}
		}
		m.clampPicker()
	}
	if status.Done {
		return nil
	}
	return m.findTick()
}

// filterPicker matches all items against the query again.
func (m *Model) filterPicker() {
	m.picker.matches = nil
	m.picker.sel, m.picker.offset = 0, 0
	m.matchPicker(0)
}

// matchPicker adds matches among items[from:] and sorts by relevance.
func (m *Model) matchPicker(from int) {
	p := &m.picker
	pattern := fuzzy.Parse(m.input.String())
	for i := from; i < len(p.items); i++ {
		if score, pos, ok := pattern.Match(p.items[i].folded); ok {
			p.matches = append(p.matches, pickMatch{i, score, pos})
		}
	}
	if len(pattern) == 0 {
		return // already in a useful order
	}
	preferShort := m.mode == modeFind
	sort.SliceStable(p.matches, func(i, j int) bool {
		a, b := p.matches[i], p.matches[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if la, lb := len(p.items[a.item].folded), len(p.items[b.item].folded); preferShort && la != lb {
			return la < lb
		}
		return a.item < b.item
	})
}

func (m *Model) clampPicker() {
	p := &m.picker
	p.sel, p.offset = clampView(p.sel, p.offset, len(p.matches), m.listHeight())
}

func (m *Model) picked() (pickItem, bool) {
	p := &m.picker
	if p.sel < 0 || p.sel >= len(p.matches) {
		return pickItem{}, false
	}
	return p.items[p.matches[p.sel].item], true
}

func (m *Model) updatePicker(msg tea.KeyMsg) tea.Cmd {
	m.clearMessage()
	p := &m.picker

	switch msg.String() {
	case "esc":
		m.closePicker()
	case "enter":
		if m.mode == modeFindText && p.text.searcher == nil {
			return m.searchText()
		}
		m.openPicked()
	case "up", "ctrl+p":
		p.sel--
		m.clampPicker()
	case "down", "ctrl+n":
		p.sel++
		m.clampPicker()
	case "pgup":
		p.sel -= m.listHeight()
		m.clampPicker()
	case "pgdown":
		p.sel += m.listHeight()
		m.clampPicker()
	case "ctrl+x":
		if m.mode == modeJump {
			m.forgetPicked()
		}
	default:
		if !m.input.handle(msg) {
			break
		}
		if m.mode == modeFindText {
			return m.textTyped()
		}
		m.filterPicker()
	}
	return nil
}

// openPicked goes into the chosen folder, or to the chosen file. If that
// fails, the list stays open with the error showing.
func (m *Model) openPicked() {
	item, ok := m.picked()
	if !ok {
		return
	}
	dir, name := item.path, ""
	if !item.isDir {
		dir, name = filepath.Split(item.path)
		dir = filepath.Clean(dir)
	}
	m.navigateThen(dir, name, func(ok bool) {
		if !ok {
			return
		}
		m.closePicker()
		if m.filter != "" { // still set if we stayed in the same folder
			m.filter = ""
			m.refreshVisible(name)
		}
		if e, _ := m.selected(); name != "" && e.Name != name {
			m.setError(errors.New(name + " no longer exists"))
		} else if item.line > 0 {
			m.goToLine = previewLine{item.path, item.line}
		}
	})
}

func (m *Model) forgetPicked() {
	item, ok := m.picked()
	if !ok {
		return
	}
	places, err := m.store.Forget(item.path)
	if err != nil {
		m.setError(err)
		return
	}
	m.places = places
	sel := m.picker.sel
	m.loadJumpItems()
	m.picker.sel = sel
	m.clampPicker()
	m.setInfo("removed from list: " + item.label)
}

// toggleBookmark adds or removes the current folder's bookmark.
func (m *Model) toggleBookmark() {
	on := !m.places.IsBookmarked(m.CurrentPath)
	places, err := m.store.SetBookmark(m.CurrentPath, on)
	if err != nil {
		m.setError(err)
		return
	}
	m.places = places
	if on {
		m.setInfo("bookmarked " + tildify(m.CurrentPath))
	} else {
		m.setInfo("removed bookmark " + tildify(m.CurrentPath))
	}
}

// ── drawing ─────────────────────────────────────────────────────────────

func (m *Model) pickerLines(width, rows int) []string {
	p := &m.picker
	lines := make([]string, rows)

	if len(p.matches) == 0 {
		msg := "nothing found"
		switch {
		case m.mode == modeFindText:
			msg = m.textSearchHint()
		case m.input.String() != "":
			msg = "no matches for “" + paths.Printable(m.input.String()) + "”"
		case m.mode == modeJump:
			msg = "no saved folders yet · b bookmarks a folder, q adds it to recent"
		case !p.status.Done:
			msg = "searching…"
		}
		lines[0] = footerStyle.Render(fit("  "+msg, width))
		return lines
	}

	for row := range lines {
		i := p.offset + row
		if i >= len(p.matches) {
			break
		}
		match := p.matches[i]
		item := p.items[match.item]
		if m.mode == modeFindText {
			lines[row] = p.textLine(item, i == p.sel, width)
			continue
		}

		label := item.label
		base, hit := fileStyle, matchStyle
		if item.isDir {
			label += string(filepath.Separator)
			base = dirStyle
		}
		prefix, star := "  ", footerStyle
		if i == p.sel {
			prefix = "▶ "
			base, hit, star = selectedStyle, selectedStyle.Underline(true), selectedStyle
		}
		if m.mode == modeJump {
			if item.bookmarked {
				prefix += "★ "
			} else {
				prefix += "  "
			}
		}
		lines[row] = star.Render(prefix) +
			renderLabel(label, match.positions, width-ansi.StringWidth(prefix), base, hit)
	}
	return lines
}

// renderLabel draws label exactly width cells wide with the matching runes
// highlighted. If it's too long the start is cut off, since the end of a path
// says the most.
func renderLabel(label string, positions []int, width int, base, hit lipgloss.Style) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(label)
	start, cut := 0, ""
	if total := ansi.StringWidth(label); total > width {
		cut = "…"
		for start < len(runes) && total > width-1 {
			start++
			total = ansi.StringWidth(string(runes[start:]))
		}
	}

	isHit := make(map[int]bool, len(positions))
	for _, pos := range positions {
		isHit[pos] = true
	}
	var b strings.Builder
	b.WriteString(base.Render(cut))
	for i := start; i < len(runes); {
		end := i + 1
		for end < len(runes) && isHit[end] == isHit[i] {
			end++
		}
		style := base
		if isHit[i] {
			style = hit
		}
		b.WriteString(style.Render(string(runes[i:end])))
		i = end
	}
	b.WriteString(base.Render(spaces(width - ansi.StringWidth(cut+string(runes[start:])))))
	return b.String()
}

// pickerStatus is the left side of the status bar while picking.
func (m *Model) pickerStatus(width int) string {
	p := &m.picker
	if m.mode == modeFindText {
		return p.textStatus(width)
	}
	pos := 0
	if len(p.matches) > 0 {
		pos = p.sel + 1
	}
	left := infoStyle.Render(fmt.Sprintf(" %d/%d", pos, len(p.matches)))
	if m.mode == modeJump {
		return left
	}
	info := "  " + plural(len(p.items), "item")
	if !p.status.Done {
		info = "  searching… " + plural(len(p.items), "item")
	} else if p.status.Truncated {
		info = fmt.Sprintf("  stopped at %d items, start deeper to find more", findLimit)
	}
	if p.status.Unreadable > 0 {
		info += " · " + plural(p.status.Unreadable, "unreadable folder")
	}
	if p.status.Ignored {
		info += " · ignored files left out"
	}
	return left + footerStyle.Render(info)
}
