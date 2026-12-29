package ui

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
	"github.com/njaal0/CLIFileDirectory/internal/state"
)

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	// Any message can change the selection or folder, so check what
	// depends on them after each.
	return m, tea.Batch(cmd, m.syncLoad(), m.syncRefresh(), m.syncPreview(), m.syncGit())
}

func (m *Model) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case dirLoadedMsg:
		m.dirLoaded(msg)

	case dirRefreshedMsg:
		m.dirRefreshed(msg)

	case tea.FocusMsg:
		m.refreshDue = true // files may have changed while the user was away

	case previewLoadedMsg:
		return m.previewLoaded(msg)

	case previewHighlightedMsg:
		m.previewHighlighted(msg)

	case gitLoadedMsg:
		m.gitLoaded(msg)

	case previewSlowMsg:
		m.previewSlow(msg)

	case findTickMsg:
		return m.findProgress(msg)

	case transferTickMsg:
		return m.transferProgress()

	case deleteCountMsg:
		m.deleteCounted(msg)

	case copiedMsg:
		m.copied(msg)

	case openFailedMsg:
		m.setError(fmt.Errorf("can't open %s: %w", msg.name, msg.err))

	case editorDoneMsg:
		m.editorDone(msg)

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampScroll()
		m.clampPicker()

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			// Quit without changing directory.
			m.ShouldPrintPath = false
			if m.job != nil && !m.quitAfterJob {
				// Clean up the incomplete copy first. Pressing ctrl+c again
				// quits right away, in case the disk has stopped responding.
				m.quitAfterJob = true
				m.cancelTransfer()
				return nil
			}
			return tea.Quit
		}

		if m.loading != nil {
			m.updateLoading(msg)
			return nil
		}

		switch m.mode {
		case modeSearch:
			m.updateSearch(msg)
		case modeNewDir, modeNewFile, modeRename:
			m.updateInput(msg)
		case modeConfirmDelete:
			m.updateConfirmDelete(msg)
		case modeConfirmUndo:
			return m.updateConfirmUndo(msg)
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

	if m.job != nil {
		switch msg.String() {
		case "esc":
			m.cancelTransfer()
			return nil
		case "q", "v", "r", "d", "delete", "u":
			m.setInfo("wait for this to finish, or press esc to stop · " + m.job.progress())
			return nil
		}
	}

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
	case "K", "shift+up":
		m.scrollPreview(-previewScroll)
	case "J", "shift+down":
		m.scrollPreview(previewScroll)
	case "ctrl+r":
		m.loadDir(m.CurrentPath, m.location().selected, func(ok bool) {
			if ok {
				m.setInfo("refreshed")
			}
		})
	case "pgup", "ctrl+b":
		m.moveSelection(-page)
	case "pgdown", "ctrl+f":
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
			return m.openExternal(m.selectedPath())
		}

	case "left", "h", "backspace":
		m.goUp()

	case "~":
		if home, err := os.UserHomeDir(); err == nil {
			m.navigate(home, "")
		}

	case " ":
		m.toggleMark()
	case "a":
		m.toggleMarkAll()
	case "c":
		m.pickUp(false)
	case "x":
		m.pickUp(true)
	case "v":
		return m.paste()

	case "esc":
		switch {
		case len(m.marks) > 0:
			m.marks = nil
		case m.filter != "":
			m.filter = ""
			m.refilter()
		default:
			m.clipboard = clipboard{}
		}

	case "/":
		m.mode = modeSearch
		m.input.set(m.filter)

	case ".":
		m.showHidden = !m.showHidden
		m.refilter()
		if m.showHidden {
			m.setInfo("showing hidden files")
		} else {
			m.setInfo("hiding hidden files")
		}
		m.saveSettings(func(s *state.Settings) { s.ShowHidden = m.showHidden })

	case "s":
		m.sortMode = m.sortMode.Next()
		m.refilter()
		m.setInfo("sorted by " + m.sortMode.String())
		m.saveSettings(func(s *state.Settings) { s.Sort = m.sortMode.String() })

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
		// Decide now what will be deleted, so it's exactly what's asked about.
		if m.deleting = m.targets(); len(m.deleting) > 0 {
			m.mode = modeConfirmDelete
			return m.startDeleteCount()
		}

	case "u":
		m.startUndo()

	case "e":
		return m.edit()

	case "o":
		return m.openExternal(m.selectedPath())

	case "y":
		return copyPath(m.selectedPath())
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
		m.refilter()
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
		old := filepath.Join(m.CurrentPath, e.Name)
		err = fs.RenameEntry(old, target)
		if err == nil && old != target {
			m.remember(undoRename, fs.RecordMove(old, target))
		}
		done = fmt.Sprintf("renamed %s → %s", e.Name, name)
		if err == nil && m.marks[e.Name] {
			m.mark(name) // keep it selected; the old name is dropped on reload
		}
	}
	if err != nil {
		m.setError(err)
		return
	}

	m.mode = modeNormal
	m.reveal(name)
	m.setInfo(done)
}

func (m *Model) updateConfirmDelete(msg tea.KeyMsg) {
	m.mode = modeNormal
	m.deleteCount.cancel()
	if msg.String() != "y" && msg.String() != "Y" {
		m.setInfo("delete cancelled")
		return
	}
	m.trash()
}

// tildify writes the home folder as ~.
func tildify(p string) string { return paths.Tildify(p) }
