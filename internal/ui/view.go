package ui

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/highlight"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

const (
	minPreviewWidth = 70 // below this terminal width the preview pane is hidden
	sizeColWidth    = 9  // fits "1023.9 MB"
	folderColWidth  = 11 // fits "1023.9 GB+" and a space
	dateColWidth    = 12
)

func (m *Model) View() string {
	if m.ShouldPrintPath {
		return ""
	}

	width := m.width
	if width <= 0 {
		width = 80
	}
	rows := m.listHeight()

	listW, previewW := width, 0
	if m.previewFits() && m.mode != modeHelp && !m.picking() {
		listW = width * 55 / 100
		previewW = width - listW - 1
	}

	var b strings.Builder
	b.WriteString(m.viewHeader(width) + "\n")
	b.WriteString(separator(listW, previewW, "┬") + "\n")

	if m.mode == modeHelp {
		for _, line := range m.helpLines(width, rows) {
			b.WriteString(line + "\n")
		}
	} else if m.picking() {
		for _, line := range m.pickerLines(width, rows) {
			b.WriteString(line + "\n")
		}
	} else {
		list := m.listLines(listW, rows)
		var pre []string
		if previewW > 0 {
			pre = m.previewLines(previewW, rows)
		}
		divider := separatorStyle.Render("│")
		for i := 0; i < rows; i++ {
			b.WriteString(list[i])
			if previewW > 0 {
				b.WriteString(divider + pre[i])
			}
			b.WriteString("\n")
		}
	}

	b.WriteString(separator(listW, previewW, "┴") + "\n")
	b.WriteString(m.viewStatus(width) + "\n")
	b.WriteString(ansi.Truncate(m.viewFooter(width), width, ""))
	return b.String()
}

// ── header ──────────────────────────────────────────────────────────────

func (m *Model) viewHeader(width int) string {
	var dirs, files int
	for _, e := range m.Entries {
		if e.IsDir {
			dirs++
		} else {
			files++
		}
	}
	hidden := 0
	if !m.showHidden {
		for _, e := range m.all {
			if e.IsHidden() {
				hidden++
			}
		}
	}

	counts := fmt.Sprintf("%s · %s", plural(dirs, "folder"), plural(files, "file"))
	if hidden > 0 {
		counts += fmt.Sprintf(" · %d hidden", hidden)
	}
	right := footerStyle.Render(counts) + " " + badgeStyle.Render("sort: "+m.sortLabel())
	if m.filter != "" {
		right = badgeStyle.Render("filter: "+paths.Printable(m.filter)) + " " + right
	}
	right += " "

	// Breadcrumb: parent path muted, current folder highlighted.
	path := paths.Display(m.CurrentPath)
	parent, current := filepath.Split(path)
	if current == "" { // filesystem root
		parent, current = "", path
	}
	star := ""
	if m.places.IsBookmarked(m.CurrentPath) {
		star = " ★"
	}
	avail := width - ansi.StringWidth(right+star) - 5 // " 📁 " plus a gap
	if avail < 10 {
		right, avail = "", width-ansi.StringWidth(star)-4
	}
	if w := ansi.StringWidth(parent + current); w > avail {
		cut := w - avail + 1
		if cut >= ansi.StringWidth(parent) {
			parent = ""
			current = ansi.Truncate(current, avail, "…")
		} else {
			parent = "…" + ansi.TruncateLeft(parent, cut, "")
		}
	}
	left := " 📁 " + footerStyle.Render(parent) + headerStyle.Render(current+star)

	return left + spaces(width-ansi.StringWidth(left)-ansi.StringWidth(right)) + right
}

// sortLabel shows the direction only when it's reversed. Names then go down
// from z, while dates and sizes go up from the oldest and smallest. An arrow
// leaves more room for the path than a word would.
func (m *Model) sortLabel() string {
	switch {
	case !m.reversed:
		return m.sortMode.String()
	case m.sortMode == fs.SortName:
		return m.sortMode.String() + " ↓"
	}
	return m.sortMode.String() + " ↑"
}

func separator(listW, previewW int, junction string) string {
	if previewW == 0 {
		return separatorStyle.Render(strings.Repeat("─", listW))
	}
	return separatorStyle.Render(strings.Repeat("─", listW) + junction + strings.Repeat("─", previewW))
}

// ── file list ───────────────────────────────────────────────────────────

func (m *Model) listLines(width, rows int) []string {
	lines := make([]string, rows)

	if len(m.Entries) == 0 {
		msg := "  empty folder"
		if m.all == nil && (m.loading != nil || m.refreshing != "") { // the first folder
			msg = "  loading…"
		} else if m.filter != "" {
			msg = "  no matches for “" + paths.Printable(m.filter) + "”"
		} else if len(m.all) > 0 {
			msg = "  only hidden files here · press . to show them"
		}
		lines[0] = footerStyle.Render(fit(msg, width))
		for i := 1; i < rows; i++ {
			lines[i] = spaces(width)
		}
		return lines
	}

	showSize := width >= 34
	showDate := width >= 56
	sizeW := sizeColWidth
	if m.sizes.shown {
		sizeW = folderColWidth
	}
	metaW := 0
	if showSize {
		metaW += sizeW
	}
	if showDate {
		metaW += 2 + dateColWidth
	}
	// Reserve a column for the scrollbar.
	nameW := width - 3 - metaW - 2 // after the cursor, selection dot and a space
	showGit := m.git.status.Any() && nameW > 10
	if showGit {
		nameW -= 2
	}
	thumbStart, thumbEnd := scrollThumb(len(m.Entries), rows, m.ScrollOffset)

	for row := 0; row < rows; row++ {
		i := m.ScrollOffset + row
		bar := " "
		if len(m.Entries) > rows {
			if row >= thumbStart && row < thumbEnd {
				bar = separatorStyle.Render("┃")
			} else {
				bar = separatorStyle.Render("│")
			}
		}
		if i >= len(m.Entries) {
			lines[row] = spaces(width-1) + bar
			continue
		}
		e := m.Entries[i]

		name := paths.Printable(e.Name)
		if e.IsDir {
			name += "/"
		}
		if e.IsSymlink {
			name += " →"
		}
		name = fit(name, nameW)

		meta := ""
		if showSize {
			size := m.folderSizeText(e)
			if !e.IsDir {
				size = fs.FormatSize(e.Size)
			}
			meta += fmt.Sprintf("%*s", sizeW, size)
		}
		if showDate {
			meta += "  " + fmt.Sprintf("%-*s", dateColWidth, formatTime(e.ModTime))
		}

		marker, markerStyle := "", footerStyle
		if showGit {
			marker, markerStyle = gitMarker(m.git.status.Of(e.Name))
			marker = " " + marker
		}

		marked := m.marks[e.Name]
		if i == m.SelectedIdx {
			cursor := "▶  "
			if marked {
				cursor = "▶● "
			}
			lines[row] = selectedStyle.Render(cursor+name+marker) + selectedMetaStyle.Render(meta+" ") + bar
			continue
		}

		style := fileStyle
		switch {
		case e.IsDir && e.IsHidden():
			style = hiddenStyle.Bold(true)
		case e.IsHidden():
			style = hiddenStyle
		case e.IsSymlink:
			style = symlinkStyle
		case e.IsDir:
			style = dirStyle
		}
		prefix := "   "
		if marked {
			prefix = keyStyle.Render(" ● ")
		}
		lines[row] = prefix + m.highlight(name, style) + markerStyle.Render(marker) + footerStyle.Render(meta+" ") + bar
	}
	return lines
}

// highlight renders name in style, underlining the part matching the filter.
func (m *Model) highlight(name string, style lipgloss.Style) string {
	if m.filter == "" {
		return style.Render(name)
	}
	name = paths.Compose(name)
	filter := paths.Fold(m.filter)
	idx := strings.Index(paths.Fold(name), filter)
	end := idx + len(filter)
	if idx < 0 || end > len(name) {
		return style.Render(name)
	}
	return style.Render(name[:idx]) + matchStyle.Render(name[idx:end]) + style.Render(name[end:])
}

func scrollThumb(total, rows, offset int) (start, end int) {
	if total <= rows {
		return 0, 0
	}
	size := rows * rows / total
	if size < 1 {
		size = 1
	}
	start = offset * (rows - size) / (total - rows)
	return start, start + size
}

// ── preview pane ────────────────────────────────────────────────────────

func (m *Model) previewLines(width, rows int) []string {
	lines := make([]string, 0, rows)
	add := func(s string) {
		if len(lines) < rows {
			lines = append(lines, s)
		}
	}
	inner := width - 2

	e, ok := m.selected()
	if ok {
		p := m.preview.data
		title := paths.Printable(e.Name)
		if e.IsDir {
			title += "/"
		}
		add(" " + headerStyle.Render(fit(title, inner)) + " ")

		switch p.kind {
		case previewNone:
			if m.preview.slow {
				add(spaces(width))
				add(" " + footerStyle.Render(fit("loading…", inner)) + " ")
			}

		case previewDir:
			start, end, pos := m.previewWindow()
			add(" " + footerStyle.Render(fit(plural(len(p.entries), "item")+pos, inner)) + " ")
			add(spaces(width))
			for _, c := range p.entries[start:end] {
				name := paths.Printable(c.Name)
				style := fileStyle
				if c.IsDir {
					name += "/"
					style = dirStyle
				}
				if c.IsHidden() {
					style = hiddenStyle
				}
				add(" " + style.Render(fit(name, inner)) + " ")
			}
			if len(p.entries) == 0 {
				add(" " + footerStyle.Render(fit("empty folder", inner)) + " ")
			}

		case previewText:
			start, end, pos := m.previewWindow()
			add(" " + footerStyle.Render(fit(fs.FormatSize(e.Size)+" · "+formatTime(e.ModTime)+pos, inner)) + " ")
			add(spaces(width))
			if len(p.lines) == 1 && p.lines[0] == "" {
				add(" " + footerStyle.Render(fit("empty file", inner)) + " ")
				break
			}
			digits := max(3, len(fmt.Sprint(len(p.lines))))
			textW := max(0, inner-digits-1)
			for i := start; i < end; i++ {
				text := previewStyle.Render(fit(p.lines[i], textW))
				if p.spans != nil {
					text = renderSpans(p.spans[i], textW)
				}
				number := lineNoStyle
				if i+1 == m.preview.line {
					number = keyStyle
				}
				add(" " + number.Render(fmt.Sprintf("%*d ", digits, i+1)) + text + " ")
			}

		case previewBinary:
			add(" " + footerStyle.Render(fit(fs.FormatSize(e.Size)+" · "+formatTime(e.ModTime), inner)) + " ")
			add(spaces(width))
			add(" " + footerStyle.Render(fit("binary file · press o to open", inner)) + " ")

		case previewSpecial:
			add(spaces(width))
			add(" " + footerStyle.Render(fit("special file · no preview", inner)) + " ")

		case previewError:
			add(spaces(width))
			add(" " + errorStyle.Render(fit(p.err, inner)) + " ")
		}
	}

	for len(lines) < rows {
		lines = append(lines, spaces(width))
	}
	return lines
}

// previewWindow returns which lines of the preview are visible, and a note
// about the position if they aren't all.
func (m *Model) previewWindow() (start, end int, pos string) {
	total := m.preview.data.previewLen()
	start = m.previewOffset(m.preview.offset)
	end = min(start+m.previewRows(), total)
	if more := m.preview.data.truncated; more || end-start < total {
		pos = fmt.Sprintf(" · %d–%d of %d", start+1, end, total)
		if more {
			pos += "+"
		}
	}
	return start, end, pos
}

// renderSpans draws a highlighted line exactly width cells wide.
func renderSpans(spans []highlight.Span, width int) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(syntaxStyles[s.Kind].Render(s.Text))
	}
	return fit(b.String(), width)
}

// ── status bar & footer ─────────────────────────────────────────────────

func (m *Model) viewStatus(width int) string {
	left := ""
	if m.picking() {
		left = m.pickerStatus(width)
	} else if e, ok := m.selected(); ok {
		left = infoStyle.Render(fmt.Sprintf(" %d/%d", m.SelectedIdx+1, len(m.Entries)))
		if len(m.marks) > 0 {
			left += keyStyle.Render(fmt.Sprintf("  ● %d selected", len(m.marks)))
		}
		meta := "  " + e.Mode.String()
		if !e.IsDir {
			meta += "  " + fs.FormatSize(e.Size)
		} else if size := m.folderSizeText(e); size != "" {
			meta += "  " + size
		}
		meta += "  " + formatTime(e.ModTime)
		left += footerStyle.Render(meta)
	} else {
		left = infoStyle.Render(" 0/0")
		if len(m.marks) > 0 {
			left += keyStyle.Render(fmt.Sprintf("  ● %d selected", len(m.marks)))
		}
	}

	message := paths.Printable(m.message)
	if m.loading != nil {
		message = m.loading.progress()
	}
	right := ""
	if message == "" && m.task == nil && m.job == nil && m.countingSizes() && !m.picking() {
		// Only if there's room, as it's less important than what's on the left.
		note := "adding up folder sizes…"
		if ansi.StringWidth(left)+2+ansi.StringWidth(note) <= width {
			right = infoStyle.Render(note) + " "
		}
	}
	if message != "" || m.task != nil || m.job != nil {
		style := infoStyle
		if m.messageErr && m.loading == nil && m.task == nil {
			style = errorStyle
		}
		msgW := width - ansi.StringWidth(left) - 2
		// What went wrong matters more than details about the item.
		if msgW < width/2 || m.messageErr && m.task == nil && ansi.StringWidth(message) > msgW {
			left = ""
			msgW = width - 2
		}
		switch { // these fit in the width by leaving out what matters least
		case m.task != nil:
			message = m.task.progress(msgW)
		case message == "":
			message = m.job.progress(msgW)
		}
		right = style.Render(ansi.Truncate(message, msgW, "…")) + " "
	}
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 0 {
		left = ansi.Truncate(left, width-ansi.StringWidth(right), "")
		gap = 0
	}
	return left + spaces(gap) + right
}

func (m *Model) viewFooter(width int) string {
	prompt := func(label, hint string) string {
		hint = footerStyle.Render("  " + hint)
		return inputLabelStyle.Render(" "+label+" ") + m.input.view() + hint
	}

	submit := func(label, verb string) string {
		if m.task != nil { // it can't be cancelled any more
			return prompt(label, "esc stop waiting")
		}
		return prompt(label, "↵ "+verb+" · esc cancel")
	}

	switch m.mode {
	case modeSearch:
		return prompt("Search:", fmt.Sprintf("%d matches · ↵ keep filter · esc clear", len(m.Entries)))
	case modeNewDir:
		return submit("New folder:", "create")
	case modeNewFile:
		return submit("New file:", "create")
	case modeRename:
		return submit("Rename to:", "rename")
	case modeConfirmDelete:
		hint := footerStyle.Render("  ") + keyStyle.Render("y") + footerStyle.Render(" yes · any other key cancels")
		return errorStyle.Render(" "+paths.Printable(m.deletePrompt(width-1-ansi.StringWidth(hint)))) + hint
	case modeConfirmUndo:
		hint := footerStyle.Render("  ") + keyStyle.Render("y") + footerStyle.Render(" yes · ")
		if m.undo[len(m.undo)-1].failed {
			hint += keyStyle.Render("s") + footerStyle.Render(" skip it · ")
		}
		return inputLabelStyle.Render(" "+paths.Printable(m.undoPrompt(width))) + hint + footerStyle.Render("any other key cancels")
	case modeConfirmRename:
		yes := footerStyle.Render("  ") + keyStyle.Render("y") + footerStyle.Render(" yes · ")
		again := keyStyle.Render("e") + footerStyle.Render(" edit again · ")
		cancel := footerStyle.Render("any other key cancels")
		room := width - 1 - ansi.StringWidth(yes+cancel)
		// The names matter more than the hint about e, which works anyway.
		if left := room - ansi.StringWidth(again); left >= min(64, ansi.StringWidth(m.bulk.prompt(math.MaxInt))) {
			room, yes = left, yes+again
		}
		return inputLabelStyle.Render(" "+paths.Printable(m.bulk.prompt(room))) + yes + cancel
	case modeFixNames:
		hint := footerStyle.Render(" · ") + keyStyle.Render("e") + footerStyle.Render(" edit again · any other key cancels")
		return errorStyle.Render(" "+paths.Printable(m.badNames.shorten(max(8, width-1-ansi.StringWidth(hint))))) + hint
	case modeHelp:
		if m.maxHelpOffset() > 0 {
			return footerStyle.Render(" ↑↓ scroll · any other key closes help")
		}
		return footerStyle.Render(" press any key to close help")
	case modeJump:
		return prompt("Jump to:", "↵ open · ctrl+x remove from list · esc cancel")
	case modeFind:
		return prompt("Find:", "↵ open · esc cancel")
	case modeFindText:
		return prompt("Search text:", "↵ open · esc cancel")
	}

	hints := append(m.contextHints(), [][2]string{
		{"↑↓", "move"}, {"→", "open"}, {"←", "up"}, {"/", "search"},
		{"tab", "jump"}, {"F", "find"}, {"space", "select"},
	}...)
	if len(m.marks) == 0 {
		hints = append(hints, [][2]string{{"c", "copy"}, {"x", "cut"}, {"d", "delete"}}...)
	}
	if len(m.undo) > 0 {
		hints = append(hints, [2]string{"u", "undo"})
	}
	hints = append(hints, [][2]string{
		{"T", "find text"}, {"b", "bookmark"}, {"-", "back"}, {"n", "folder"}, {"f", "file"},
		{"r", "rename"}, {"e", "edit"}, {".", "hidden"}, {"s", "sort"}, {"z", "folder sizes"},
	}...)
	tail := []([2]string){{"?", "help"}, {"q", "cd & quit"}}

	render := func(h [2]string) string {
		return keyStyle.Render(h[0]) + footerStyle.Render(" "+h[1])
	}
	used := 0
	for _, h := range tail {
		used += ansi.StringWidth(render(h)) + 3
	}
	var parts []string
	for _, h := range hints {
		w := ansi.StringWidth(render(h)) + 3
		if used+w > width {
			break
		}
		parts = append(parts, render(h))
		used += w
	}
	for _, h := range tail {
		parts = append(parts, render(h))
	}
	return " " + strings.Join(parts, "   ")
}

// contextHints are the keys that matter most right now. The one for esc
// follows the same order as esc itself.
func (m *Model) contextHints() [][2]string {
	switch { // then esc is the only key that works
	case m.task != nil:
		return [][2]string{{"esc", "stop waiting"}}
	case m.loading != nil:
		return [][2]string{{"esc", "stop loading"}}
	}
	var hints [][2]string
	n := len(m.marks)
	if n > 0 {
		hints = append(hints, [][2]string{
			{"c", fmt.Sprintf("copy %d", n)}, {"x", fmt.Sprintf("cut %d", n)}, {"d", fmt.Sprintf("delete %d", n)},
		}...)
	}
	pasting := len(m.clipboard.paths)
	if pasting > 0 && m.job == nil {
		verb := "copy"
		if m.clipboard.move {
			verb = "move"
		}
		hints = append(hints, [2]string{"v", fmt.Sprintf("%s %d here", verb, pasting)})
	}
	esc := ""
	switch {
	case m.job != nil:
		esc = "stop"
	case n > 0:
		esc = "unselect"
	case m.filter != "":
		esc = "clear filter"
	case m.countingSizes():
		esc = "stop adding up"
	case pasting > 0:
		esc = "cancel paste"
	}
	if esc != "" {
		hints = append(hints, [2]string{"esc", esc})
	}
	if n > 0 {
		hints = append(hints, [2]string{"R", fmt.Sprintf("rename %d", n)})
	}
	return hints
}

// ── help ────────────────────────────────────────────────────────────────

// helpContent lays out the help, in two columns if that's needed and fits.
func helpContent(width, rows int) []string {
	sections := []struct {
		title string
		keys  [][2]string
	}{
		{"Navigate", [][2]string{
			{"↑ ↓  k j", "move selection"},
			{"→  l  ↵", "open folder"},
			{"←  h  ⌫", "go to parent folder"},
			{"g  G", "jump to top / bottom"},
			{"PgUp PgDn", "page up / down"},
			{"~", "go to home folder"},
			{"-  +", "go back / forward"},
			{"tab", "jump to bookmark or recent"},
			{"b", "bookmark this folder (on/off)"},
		}},
		{"Find & view", [][2]string{
			{"/", "filter by name (↵ keep, esc clear)"},
			{"F", "find in subfolders"},
			{"T", "search text in files below"},
			{".", "show / hide hidden files"},
			{"s", "cycle sort: name, modified, size"},
			{"S", "reverse the sort order"},
			{"z", "add up folder sizes (on/off)"},
			{"J  K", "scroll the preview"},
			{"ctrl+r", "refresh files and git status"},
			{"M A ? !", "git: modified, added, new, conflict"},
			{"e", "edit file in $EDITOR"},
			{"o  ↵ on file", "open with default app"},
			{"y", "copy path to clipboard"},
		}},
		{"Manage", [][2]string{
			{"n", "new folder"},
			{"f", "new file"},
			{"r", "rename"},
			{"R", "rename several in $EDITOR"},
			{"space  a", "select one / all"},
			{"c  x", "copy / cut, then go to a folder"},
			{"v", "paste here (never overwrites)"},
			{"d", "move to Trash (asks first)"},
			{"u", "undo move, rename or trash"},
			{"esc", "stop, unselect or clear"},
		}},
		{"Quit", [][2]string{
			{"q", "quit and cd into this folder"},
			{"ctrl+c", "quit and stay where you were"},
		}},
	}

	var lines []string
	lines = append(lines, "")
	for _, s := range sections {
		lines = append(lines, "  "+headerStyle.Render(s.title))
		for _, k := range s.keys {
			lines = append(lines, "    "+keyStyle.Render(fmt.Sprintf("%-14s", k[0]))+footerStyle.Render(k[1]))
		}
		lines = append(lines, "")
	}

	// Two columns when the terminal is too short for one.
	if len(lines) > rows && width >= 90 {
		half := (len(lines) + 1) / 2
		for half < len(lines) && lines[half] != "" {
			half++
		}
		left, right := lines[:half], lines[half:]
		var merged []string
		colW := width / 2
		for i := 0; i < len(left) || i < len(right); i++ {
			l, r := "", ""
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			merged = append(merged, l+spaces(colW-ansi.StringWidth(l))+r)
		}
		lines = merged
	}

	return lines
}

func (m *Model) maxHelpOffset() int {
	return max(0, len(helpContent(m.width, m.listHeight()))-m.listHeight())
}

func (m *Model) helpLines(width, rows int) []string {
	lines := helpContent(width, rows)
	offset := min(m.helpOffset, m.maxHelpOffset())
	out := make([]string, rows)
	for i := range out {
		if offset+i < len(lines) {
			out[i] = ansi.Truncate(lines[offset+i], width, "")
		}
	}
	return out
}

// ── helpers ─────────────────────────────────────────────────────────────

// fit truncates text, which may be styled, to w cells and pads it to exactly w.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return s + spaces(w-ansi.StringWidth(s))
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(" ", n)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if t.Year() == time.Now().Year() {
		return t.Format("Jan _2 15:04")
	}
	return t.Format("Jan _2  2006")
}
