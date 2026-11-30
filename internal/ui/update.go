package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/aymanbagabas/go-osc52/v2"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
)

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	// Any message can change the selection, so check the preview after each.
	return m, tea.Batch(cmd, m.syncPreview())
}

func (m *Model) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case previewLoadedMsg:
		m.previewLoaded(msg)

	case previewSlowMsg:
		m.previewSlow(msg)

	case findTickMsg:
		return m.findProgress(msg)

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampScroll()
		m.clampPicker()

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			// Quit without changing directory.
			m.ShouldPrintPath = false
			return tea.Quit
		}

		switch m.mode {
		case modeSearch:
			m.updateSearch(msg)
		case modeNewDir, modeNewFile, modeRename:
			m.updateInput(msg)
		case modeConfirmDelete:
			m.updateConfirmDelete(msg)
		case modeHelp:
			m.updateHelp(msg)
		case modeJump, modeFind:
			m.updatePicker(msg)
		default:
			return m.updateNormal(msg)
		}
	}
	return nil
}

func (m *Model) updateNormal(msg tea.KeyMsg) tea.Cmd {
	m.clearMessage()
	page := m.listHeight()

	switch msg.String() {
	case "q":
		m.ShouldPrintPath = true
		return tea.Quit

	case "?":
		m.mode = modeHelp
		m.helpOffset = 0

	case "-", "alt+left":
		m.goBack()
	case "+", "=", "alt+right": // "=" is an unshifted "+" on US keyboards
		m.goForward()

	case "tab":
		m.startJump()
	case "F":
		return m.startFind()
	case "b":
		m.toggleBookmark()

	case "up", "k":
		m.moveSelection(-1)
	case "down", "j":
		m.moveSelection(1)
	case "pgup", "ctrl+b":
		m.moveSelection(-page)
	case "pgdown", "ctrl+f", " ":
		m.moveSelection(page)
	case "home", "g":
		m.moveSelection(-len(m.Entries))
	case "end", "G":
		m.moveSelection(len(m.Entries))

	case "right", "l", "enter":
		e, ok := m.selected()
		if !ok {
			break
		}
		if e.IsDir {
			m.navigate(filepath.Join(m.CurrentPath, e.Name), "")
		} else if msg.String() == "enter" {
			m.openExternal(m.selectedPath())
		}

	case "left", "h", "backspace":
		m.goUp()

	case "~":
		if home, err := os.UserHomeDir(); err == nil {
			m.navigate(home, "")
		}

	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.reload("")
		}

	case "/":
		m.mode = modeSearch
		m.input.set(m.filter)

	case ".":
		m.showHidden = !m.showHidden
		m.reload("")
		if m.showHidden {
			m.setInfo("showing hidden files")
		} else {
			m.setInfo("hiding hidden files")
		}

	case "s":
		m.sortMode = m.sortMode.Next()
		m.reload("")
		m.setInfo("sorted by " + m.sortMode.String())

	case "n":
		m.mode = modeNewDir
		m.input.set("")

	case "f":
		m.mode = modeNewFile
		m.input.set("")

	case "r":
		if e, ok := m.selected(); ok {
			m.mode = modeRename
			m.input.set(e.Name)
			if !e.IsDir {
				m.input.selectStem()
			}
		}

	case "d", "delete":
		if _, ok := m.selected(); ok {
			m.mode = modeConfirmDelete
		}

	case "o":
		m.openExternal(m.selectedPath())

	case "y":
		p := m.selectedPath()
		if err := copyToClipboard(p); err != nil {
			m.setError(err)
		} else {
			m.setInfo("copied " + tildify(p))
		}
	}
	return nil
}

// goUp moves to the parent directory, keeping the folder we came from selected.
func (m *Model) goUp() {
	parent := filepath.Dir(m.CurrentPath)
	if parent == m.CurrentPath {
		return
	}
	m.navigate(parent, filepath.Base(m.CurrentPath))
}

// updateHelp scrolls the help. Any other key closes it.
func (m *Model) updateHelp(msg tea.KeyMsg) {
	switch msg.String() {
	case "up", "k":
		m.helpOffset = max(0, m.helpOffset-1)
	case "down", "j":
		m.helpOffset = min(m.helpOffset+1, m.maxHelpOffset())
	default:
		m.mode = modeNormal
	}
}

func (m *Model) updateSearch(msg tea.KeyMsg) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.filter = ""
		m.reload("")
	case tea.KeyEnter:
		m.mode = modeNormal
		if m.filter != "" {
			m.setInfo(fmt.Sprintf("%d matches · esc to clear filter", len(m.Entries)))
		}
	case tea.KeyUp:
		m.moveSelection(-1)
	case tea.KeyDown:
		m.moveSelection(1)
	case tea.KeyRight:
		if e, ok := m.selected(); ok && e.IsDir {
			m.mode = modeNormal
			m.navigate(filepath.Join(m.CurrentPath, e.Name), "")
			return
		}
		m.input.handle(msg)
	default:
		if m.input.handle(msg) {
			m.filter = m.input.String()
			m.refreshVisible("")
		}
	}
}

func (m *Model) updateInput(msg tea.KeyMsg) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		return
	case tea.KeyEnter:
		m.submitInput()
		return
	}
	m.input.handle(msg)
}

func (m *Model) submitInput() {
	name := m.input.String()
	if err := fs.ValidateName(name); err != nil {
		m.setError(err)
		return // stay in input mode so the name can be fixed
	}
	target := filepath.Join(m.CurrentPath, name)

	var err error
	var done string
	switch m.mode {
	case modeNewDir:
		err = fs.CreateDir(target)
		done = "created folder " + name
	case modeNewFile:
		err = fs.CreateFile(target)
		done = "created file " + name
	case modeRename:
		e, _ := m.selected()
		err = fs.RenameEntry(filepath.Join(m.CurrentPath, e.Name), target)
		done = fmt.Sprintf("renamed %s → %s", e.Name, name)
	}
	if err != nil {
		m.setError(err)
		return
	}

	m.mode = modeNormal
	// Make sure the result is visible even if it's hidden or filtered out.
	if strings.HasPrefix(name, ".") {
		m.showHidden = true
	}
	if m.filter != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(m.filter)) {
		m.filter = ""
	}
	m.reload(name)
	m.setInfo(done)
}

func (m *Model) updateConfirmDelete(msg tea.KeyMsg) {
	m.mode = modeNormal
	if msg.String() != "y" && msg.String() != "Y" {
		m.setInfo("delete cancelled")
		return
	}
	e, ok := m.selected()
	if !ok {
		return
	}
	if err := fs.MoveToTrash(filepath.Join(m.CurrentPath, e.Name)); err != nil {
		m.setError(err)
		return
	}
	idx := m.SelectedIdx
	m.reload("")
	m.SelectedIdx = idx
	m.clampScroll()
	m.setInfo("moved " + e.Name + " to Trash")
}

// openExternal opens a file or folder with the system's default application.
func (m *Model) openExternal(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Start(); err != nil {
		m.setError(fmt.Errorf("cannot open: %w", err))
		return
	}
	go cmd.Wait() //nolint:errcheck // reap the child; result doesn't matter
	m.setInfo("opened " + filepath.Base(path))
}

func copyToClipboard(s string) error {
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("pbcopy")
		cmd.Stdin = strings.NewReader(s)
		return cmd.Run()
	}
	// OSC 52 asks the terminal itself to set the clipboard; works over SSH too.
	_, err := osc52.New(s).WriteTo(os.Stderr)
	return err
}

func tildify(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if p == home {
			return "~"
		}
		if strings.HasPrefix(p, home+string(filepath.Separator)) {
			return "~" + p[len(home):]
		}
	}
	return p
}
