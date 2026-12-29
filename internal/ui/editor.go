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
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

// statFile is replaced in tests to simulate a slow disk.
var statFile = os.Stat

type editorDoneMsg struct {
	path string
	err  error
	undo []fs.Moved // the moves that can be undone for this file, see findUndo
}

// editorSetting returns the user's editor and which variable it's from, if any.
func editorSetting() (editor, variable string) {
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if editor := strings.TrimSpace(os.Getenv(name)); editor != "" {
			return editor, "$" + name
		}
	}
	return "", ""
}

// editorCommand returns the user's editor. Like in git, the setting can include
// options, as in "code --wait". Without one we prefer nano, which shows how to
// exit it.
func editorCommand() string {
	if editor, _ := editorSetting(); editor != "" {
		return editor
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
	dir, path := m.CurrentPath, filepath.Join(m.CurrentPath, e.Name)
	stat, steps := statFile, m.undoMoves()
	t := &task{doing: "opening " + e.Name, left: "stopped opening " + e.Name, drops: true}
	return m.runTask(t, func() taskResult {
		info, err := stat(path)
		if err != nil {
			return func(waiting bool) tea.Cmd {
				if waiting {
					m.setError(errors.New(shortError(err)))
				}
				return nil
			}
		}
		if !info.Mode().IsRegular() { // opening a pipe could block forever
			return func(waiting bool) tea.Cmd {
				if waiting {
					m.setInfo("only files can be edited · → opens folders")
				}
				return nil
			}
		}

		cmd := editorFor(editorCommand(), path)
		cmd.Dir = dir
		cmd.Stdout = os.Stderr // stdout is captured by the shell function
		undo := findUndo(steps, path)
		return func(waiting bool) tea.Cmd {
			if !waiting {
				return nil // an editor opening by itself would be a surprise
			}
			return tea.ExecProcess(cmd, func(err error) tea.Msg {
				return editorDoneMsg{path, err, undo}
			})
		}
	})
}

func (m *Model) editorDone(msg editorDoneMsg) tea.Cmd {
	name := filepath.Base(msg.path)
	t := &task{doing: "checking " + name, left: "still checking " + name + " in the background"}
	return m.runTask(t, func() taskResult {
		updated := updateMoves(msg.undo, msg.path)
		return func(waiting bool) tea.Cmd {
			m.updateUndo(updated)
			if waiting {
				m.reload("")
			} else {
				m.refreshDue = true
			}
			if msg.err != nil {
				m.setError(editorError(msg.err))
			}
			return nil
		}
	})
}

func editorError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 127 { // from sh
		_, variable := editorSetting()
		if variable == "" {
			variable = "set $EDITOR"
		}
		// Short, so that there's room on screen for what comes after it.
		return fmt.Errorf("can't find the editor %q (%s)", ansi.Truncate(editorCommand(), 20, "…"), variable)
	}
	return fmt.Errorf("the editor failed: %w", err)
}
