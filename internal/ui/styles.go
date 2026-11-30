package ui

import (
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/njaal0/CLIFileDirectory/internal/highlight"
)

// renderer is bound to stderr — the actual terminal output — so that lipgloss
// correctly detects color support even when stdout is piped (e.g. via a shell
// wrapper that captures the selected path).
var renderer = lipgloss.NewRenderer(os.Stderr)

// Palette (256-color). Everything in the UI is built from these.
const (
	colAccent   = lipgloss.Color("63")  // headers, labels, keys
	colSelectBg = lipgloss.Color("62")  // selected row
	colDir      = lipgloss.Color("69")  // directories
	colText     = lipgloss.Color("252") // files
	colBright   = lipgloss.Color("230") // text on dark/accent backgrounds
	colMuted    = lipgloss.Color("241") // secondary info
	colFaint    = lipgloss.Color("237") // separators
	colInputBg  = lipgloss.Color("236") // text inputs
	colWarn     = lipgloss.Color("168") // errors and destructive prompts
)

var (
	headerStyle = renderer.NewStyle().Bold(true).Foreground(colAccent)

	selectedStyle = renderer.NewStyle().
			Foreground(colBright).
			Background(colSelectBg).
			Bold(true)
	selectedMetaStyle = renderer.NewStyle().
				Foreground(colBright).
				Background(colSelectBg)

	dirStyle     = renderer.NewStyle().Foreground(colDir).Bold(true)
	fileStyle    = renderer.NewStyle().Foreground(colText)
	hiddenStyle  = renderer.NewStyle().Foreground(colMuted)
	symlinkStyle = renderer.NewStyle().Foreground(colDir).Italic(true)
	matchStyle   = renderer.NewStyle().Foreground(colBright).Underline(true)

	footerStyle    = renderer.NewStyle().Foreground(colMuted)
	keyStyle       = renderer.NewStyle().Foreground(colAccent).Bold(true)
	separatorStyle = renderer.NewStyle().Foreground(colFaint)
	lineNoStyle    = renderer.NewStyle().Foreground(colFaint)
	previewStyle   = renderer.NewStyle().Foreground(colText)

	infoStyle  = renderer.NewStyle().Foreground(colAccent)
	errorStyle = renderer.NewStyle().Foreground(colWarn).Bold(true)

	inputLabelStyle = renderer.NewStyle().Foreground(colAccent).Bold(true)
	inputStyle      = renderer.NewStyle().Foreground(colBright).Background(colInputBg)
	cursorStyle     = renderer.NewStyle().Foreground(colInputBg).Background(colBright)

	badgeStyle = renderer.NewStyle().Foreground(colBright).Background(colSelectBg).Padding(0, 1)
)

// syntaxStyles colors source code in the preview.
var syntaxStyles = map[highlight.Kind]lipgloss.Style{
	highlight.Plain:   previewStyle,
	highlight.Comment: renderer.NewStyle().Foreground(colMuted).Italic(true),
	highlight.Keyword: renderer.NewStyle().Foreground(colAccent).Bold(true),
	highlight.String:  renderer.NewStyle().Foreground(colDir),
	highlight.Number:  renderer.NewStyle().Foreground(colDir),
	highlight.Name:    renderer.NewStyle().Foreground(colBright),
}
