package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/aymanbagabas/go-osc52/v2"
	tea "github.com/charmbracelet/bubbletea"
)

// ── opening files ───────────────────────────────────────────────────────

// openFailsWithin is how soon a failure means that a file couldn't be opened.
// xdg-open can keep running until the app it opened is closed, and then the
// exit code is about something else.
const openFailsWithin = 5 * time.Second

type openFailedMsg struct {
	name string
	err  error
}

// openExternal opens a file or folder with the system's default application.
func (m *Model) openExternal(path string) tea.Cmd {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", path)
	default:
		cmd = exec.Command("xdg-open", path)
		detach(cmd)
	}
	name := filepath.Base(path)
	m.setInfo("opening " + name)
	return func() tea.Msg {
		if err := runOpener(cmd, openFailsWithin); err != nil {
			return openFailedMsg{name, err}
		}
		return nil
	}
}

func runOpener(cmd *exec.Cmd, failsWithin time.Duration) error {
	start := time.Now()
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Errorf("%s isn't installed", filepath.Base(cmd.Path))
	case errors.As(err, &exit):
		if time.Since(start) > failsWithin {
			return nil
		}
		return errors.New("no app could open it")
	}
	return err
}

// ── clipboard ───────────────────────────────────────────────────────────

// clipboardTimeout is for clipboard programs that can't reach the desktop.
const clipboardTimeout = 2 * time.Second

type copiedMsg struct {
	path string
	// viaTerminal means that we asked the terminal to copy. It doesn't answer,
	// so we can't know if it did.
	viaTerminal bool
	err         error
}

func copyPath(path string) tea.Cmd {
	return func() tea.Msg {
		for _, args := range clipboardCommands(runtime.GOOS, os.Getenv) {
			if runClipboard(args, path, clipboardTimeout) == nil {
				return copiedMsg{path: path}
			}
		}
		// OSC 52 is the only way that works over SSH.
		_, err := osc52.New(path).WriteTo(os.Stderr)
		return copiedMsg{path, true, err}
	}
}

// clipboardCommands returns the programs to try, best first. On Linux it
// depends on which kind of desktop we can reach, if any.
func clipboardCommands(goos string, getenv func(string) string) [][]string {
	if goos == "darwin" {
		return [][]string{{"pbcopy"}}
	}
	var out [][]string
	if getenv("WAYLAND_DISPLAY") != "" {
		out = append(out, []string{"wl-copy"})
	}
	if getenv("DISPLAY") != "" {
		out = append(out, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
	}
	return out
}

// runClipboard doesn't capture any output. These programs leave a copy of
// themselves running to hold the text, and we would wait for that as well.
func runClipboard(args []string, text string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = strings.NewReader(text)
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

func (m *Model) copied(msg copiedMsg) {
	switch {
	case msg.err != nil:
		m.setError(fmt.Errorf("can't copy: %w", msg.err))
	case msg.viaTerminal:
		m.setInfo("asked the terminal to copy " + tildify(msg.path) + " (not all can)")
	default:
		m.setInfo("copied " + tildify(msg.path))
	}
}
