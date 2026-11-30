package ui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/njaal0/CLIFileDirectory/internal/git"
)

// gitTimeout is how long a huge repository may take before we give up on it.
const gitTimeout = 10 * time.Second

// gitState tracks the git markers for the current folder. Like previews, they
// are loaded in the background.
type gitState struct {
	id     int  // identifies the latest request; older results are dropped
	stale  bool // the folder was (re)loaded since the last request
	status git.Status
	cancel context.CancelFunc
}

type gitLoadedMsg struct {
	id     int
	status git.Status
}

// syncGit starts reading the status if the folder has been (re)loaded.
func (m *Model) syncGit() tea.Cmd {
	if !m.git.stale {
		return nil
	}
	if m.git.cancel != nil {
		m.git.cancel() // stops a git process that's still running
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	m.git.id++
	m.git.stale = false
	m.git.cancel = cancel

	id, dir := m.git.id, m.CurrentPath
	return func() tea.Msg {
		defer cancel()
		// Without a status there are simply no markers. That's normal, for
		// instance if git isn't installed, so it isn't shown as an error.
		status, err := git.Read(ctx, dir)
		if err != nil {
			status = git.Status{}
		}
		return gitLoadedMsg{id, status}
	}
}

func (m *Model) gitLoaded(msg gitLoadedMsg) {
	if msg.id == m.git.id {
		m.git.status = msg.status
	}
}

func gitMarker(s git.State) (string, lipgloss.Style) {
	switch s {
	case git.Untracked:
		return "?", footerStyle
	case git.Added:
		return "A", dirStyle
	case git.Modified:
		return "M", keyStyle
	case git.Conflict:
		return "!", errorStyle
	}
	return " ", footerStyle
}
