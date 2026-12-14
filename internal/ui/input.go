package ui

import (
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

// textInput is a minimal single-line editor that works on runes, so
// non-ASCII names (æøå, emoji, …) edit correctly.
type textInput struct {
	value  []rune
	cursor int
}

func (t *textInput) set(s string) {
	t.value = []rune(s)
	t.cursor = len(t.value)
}

func (t *textInput) String() string { return string(t.value) }

// handle applies an editing key and reports whether the text changed.
func (t *textInput) handle(msg tea.KeyMsg) bool {
	switch msg.Type {
	case tea.KeyRunes, tea.KeySpace:
		r := msg.Runes
		if msg.Type == tea.KeySpace {
			r = []rune{' '}
		}
		if msg.Paste {
			// Copied text often ends with a line break.
			r = []rune(strings.Trim(string(r), "\r\n"))
		}
		t.value = append(t.value[:t.cursor], append(append([]rune{}, r...), t.value[t.cursor:]...)...)
		t.cursor += len(r)
		return true
	case tea.KeyBackspace:
		if t.cursor > 0 {
			t.value = append(t.value[:t.cursor-1], t.value[t.cursor:]...)
			t.cursor--
			return true
		}
	case tea.KeyDelete:
		if t.cursor < len(t.value) {
			t.value = append(t.value[:t.cursor], t.value[t.cursor+1:]...)
			return true
		}
	case tea.KeyLeft:
		if t.cursor > 0 {
			t.cursor--
		}
	case tea.KeyRight:
		if t.cursor < len(t.value) {
			t.cursor++
		}
	case tea.KeyHome, tea.KeyCtrlA:
		t.cursor = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		t.cursor = len(t.value)
	case tea.KeyCtrlU:
		if t.cursor > 0 {
			t.value = t.value[t.cursor:]
			t.cursor = 0
			return true
		}
	case tea.KeyCtrlW:
		if t.cursor > 0 {
			i := t.cursor
			for i > 0 && unicode.IsSpace(t.value[i-1]) {
				i--
			}
			for i > 0 && !unicode.IsSpace(t.value[i-1]) && t.value[i-1] != '.' {
				i--
			}
			if i == t.cursor {
				i--
			}
			t.value = append(t.value[:i], t.value[t.cursor:]...)
			t.cursor = i
			return true
		}
	}
	return false
}

// selectStem puts the cursor before the file extension, so renaming
// "report.pdf" starts editing at "report|.pdf".
func (t *textInput) selectStem() {
	s := string(t.value)
	if i := strings.LastIndex(s, "."); i > 0 {
		t.cursor = len([]rune(s[:i]))
	}
}

// view renders the text with a block cursor.
func (t *textInput) view() string {
	before := paths.Printable(string(t.value[:t.cursor]))
	cursorChar := " "
	after := ""
	if t.cursor < len(t.value) {
		cursorChar = paths.Printable(string(t.value[t.cursor]))
		after = paths.Printable(string(t.value[t.cursor+1:]))
	}
	return inputStyle.Render(before) + cursorStyle.Render(cursorChar) + inputStyle.Render(after)
}
