package ui

import (
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/njaal0/CLIFileDirectory/internal/highlight"
)

// renderer is bound to stderr — the actual terminal output — so that lipgloss
// correctly detects color support even when stdout is piped (e.g. via a shell
// wrapper that captures the selected path).
var renderer = lipgloss.NewRenderer(os.Stderr)

// DetectTheme chooses colors for a light or dark background. $NAVCD_THEME can
// be "light" or "dark". Otherwise we ask the terminal. That must happen before
// the app starts reading keys, or the answer could be taken for typing.
func DetectTheme() {
	switch strings.ToLower(os.Getenv("NAVCD_THEME")) {
	case "light":
		renderer.SetHasDarkBackground(false)
	case "dark":
		renderer.SetHasDarkBackground(true)
	default:
		renderer.HasDarkBackground() // remembers the answer
	}
}

// Palette (256-color). Everything in the UI is built from these.
var (
	colAccent  = lipgloss.AdaptiveColor{Light: "61", Dark: "63"}   // headers, labels, keys
	colDir     = lipgloss.AdaptiveColor{Light: "26", Dark: "69"}   // directories
	colText    = lipgloss.AdaptiveColor{Light: "235", Dark: "252"} // files
	colStrong  = lipgloss.AdaptiveColor{Light: "16", Dark: "230"}  // matches, names in code, typed text
	colMuted   = lipgloss.AdaptiveColor{Light: "241", Dark: "241"} // secondary info
	colFaint   = lipgloss.AdaptiveColor{Light: "250", Dark: "237"} // separators
	colInputBg = lipgloss.AdaptiveColor{Light: "254", Dark: "236"} // text inputs
	colWarn    = lipgloss.AdaptiveColor{Light: "161", Dark: "168"} // errors and destructive prompts

	// The selected row and badges look the same in both.
	colSelectBg = lipgloss.Color("62")
	colSelectFg = lipgloss.Color("230")
)

var (
	headerStyle = renderer.NewStyle().Bold(true).Foreground(colAccent)

	selectedStyle = renderer.NewStyle().
			Foreground(colSelectFg).
			Background(colSelectBg).
			Bold(true)
	selectedMetaStyle = renderer.NewStyle().
				Foreground(colSelectFg).
				Background(colSelectBg)

	dirStyle     = renderer.NewStyle().Foreground(colDir).Bold(true)
	fileStyle    = renderer.NewStyle().Foreground(colText)
	hiddenStyle  = renderer.NewStyle().Foreground(colMuted)
	symlinkStyle = renderer.NewStyle().Foreground(colDir).Italic(true)
	matchStyle   = renderer.NewStyle().Foreground(colStrong).Underline(true)

	footerStyle    = renderer.NewStyle().Foreground(colMuted)
	keyStyle       = renderer.NewStyle().Foreground(colAccent).Bold(true)
	separatorStyle = renderer.NewStyle().Foreground(colFaint)
	lineNoStyle    = renderer.NewStyle().Foreground(colFaint)
	previewStyle   = renderer.NewStyle().Foreground(colText)

	infoStyle  = renderer.NewStyle().Foreground(colAccent)
	errorStyle = renderer.NewStyle().Foreground(colWarn).Bold(true)

	inputLabelStyle = renderer.NewStyle().Foreground(colAccent).Bold(true)
	inputStyle      = renderer.NewStyle().Foreground(colStrong).Background(colInputBg)
	cursorStyle     = renderer.NewStyle().Foreground(colInputBg).Background(colStrong)

	badgeStyle = renderer.NewStyle().Foreground(colSelectFg).Background(colSelectBg).Padding(0, 1)
)

// syntaxStyles colors source code in the preview.
var syntaxStyles = map[highlight.Kind]lipgloss.Style{
	highlight.Plain:   previewStyle,
	highlight.Comment: renderer.NewStyle().Foreground(colMuted).Italic(true),
	highlight.Keyword: renderer.NewStyle().Foreground(colAccent).Bold(true),
	highlight.String:  renderer.NewStyle().Foreground(colDir),
	highlight.Number:  renderer.NewStyle().Foreground(colDir),
	highlight.Name:    renderer.NewStyle().Foreground(colStrong),
}
