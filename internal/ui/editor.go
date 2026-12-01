package ui

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type editorDoneMsg struct {
	path string
	err  error
	// undoFrom has the original paths of the moves that can be undone for this
	// file. See findUndo.
	undoFrom map[string]bool
}

// editorCommand returns the user's editor. Like in git, the setting can include
// options, as in "code --wait". Without one we prefer nano, which shows how to
// exit it.
func editorCommand() string {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if editor := strings.TrimSpace(os.Getenv(name)); editor != "" {
			return editor
		}
	}
	if runtime.GOOS == "windows" {
		return "notepad"
	}
	if _, err := exec.LookPath("nano"); err == nil {
		return "nano"
	}
	return "vi"
}

// editorFor returns the command that edits path.
func editorFor(editor, path string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		args := append(strings.Fields(editor), path)
		return exec.Command(args[0], args[1:]...)
	}
	// The shell handles quotes in the setting. The path is passed separately,
	// so nothing in a file's name is ever run.
	return exec.Command("sh", "-c", editor+` "$@"`, "navcd", path)
}

// edit opens the current file in the user's editor, and pauses the app until
// it's closed.
func (m *Model) edit() tea.Cmd {
	e, ok := m.selected()
	if !ok {
		return nil
	}
	path := filepath.Join(m.CurrentPath, e.Name)
	info, err := os.Stat(path)
	if err != nil {
		m.setError(errors.New(shortError(err)))
		return nil
	}
	if !info.Mode().IsRegular() { // opening a pipe could block forever
		m.setInfo("only files can be edited · → opens folders")
		return nil
	}

	cmd := editorFor(editorCommand(), path)
	cmd.Dir = m.CurrentPath
	cmd.Stdout = os.Stderr // stdout is captured by the shell function
	undoFrom := m.findUndo(path)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return editorDoneMsg{path, err, undoFrom}
	})
}

func (m *Model) editorDone(msg editorDoneMsg) {
	m.updateUndo(msg.path, msg.undoFrom)
	m.reload("")

	var exit *exec.ExitError
	switch {
	case errors.As(msg.err, &exit) && exit.ExitCode() == 127: // from sh
		m.setError(fmt.Errorf("can't find the editor %q, check $VISUAL and $EDITOR", editorCommand()))
	case msg.err != nil:
		m.setError(fmt.Errorf("the editor failed: %w", msg.err))
	}
}
