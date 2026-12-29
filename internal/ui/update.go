package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/njaal0/CLIFileDirectory/internal/fs"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
	"github.com/njaal0/CLIFileDirectory/internal/state"
)

// These are replaced in tests to simulate a slow disk.
var (
	createDir   = fs.CreateDir
	createFile  = fs.CreateFile
	renameEntry = fs.RenameEntry
)

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	// Any message can change the selection or folder, so check what
	// depends on them after each.
	return m, tea.Batch(cmd, m.syncLoad(), m.syncRefresh(), m.syncSizes(), m.syncPreview(), m.syncGit())
}

func (m *Model) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case dirLoadedMsg:
		m.dirLoaded(msg)

	case dirRefreshedMsg:
		m.dirRefreshed(msg)

	case taskDoneMsg:
		return m.taskDone(msg)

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

	case textTickMsg:
		return m.textProgress(msg)

	case transferTickMsg:
		return m.transferProgress()

	case sizesTickMsg:
		m.sizesProgress()

	case deleteCountMsg:
		m.deleteCounted(msg)

	case copiedMsg:
		m.copied(msg)

	case openFailedMsg:
		m.setError(fmt.Errorf("can't open %s: %w", msg.name, msg.err))

	case editorDoneMsg:
		return m.editorDone(msg)

	case namesEditedMsg:
		return m.namesEdited(msg)

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampScroll()
		m.clampPicker()

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			// Quit without changing directory.
			m.ShouldPrintPath = false
			if m.job != nil && !m.quitAfterJob {
				// Clean up an incomplete copy, or finish deleting an item,
				// first. Pressing ctrl+c again quits right away, in case the
				// disk has stopped responding.
				m.quitAfterJob = true
				m.clearSizes()
				m.picker.stop()
				m.cancelTransfer()
				return nil
			}
			return m.quit()
		}

		if m.task != nil {
			m.updateTask(msg)
			return nil
		}
		if m.loading != nil {
			m.updateLoading(msg)
			return nil
		}

		switch m.mode {
		case modeSearch:
			m.updateSearch(msg)
		case modeNewDir, modeNewFile, modeRename:
			return m.updateInput(msg)
		case modeConfirmDelete:
			return m.updateConfirmDelete(msg)
		case modeConfirmUndo:
			return m.updateConfirmUndo(msg)
		case modeConfirmRename:
			return m.updateConfirmRename(msg)
		case modeFixNames:
			return m.updateFixNames(msg)
		case modeHelp:
			m.updateHelp(msg)
		case modeJump, modeFind, modeFindText:
			return m.updatePicker(msg)
		default:
			return m.updateNormal(msg)
		}
	}
	return nil
}

// quit stops what's running in the background and closes the app.
func (m *Model) quit() tea.Cmd {
	m.clearSizes()
	m.picker.stop()
	m.namesFiles.removeAll()
	return tea.Quit
}

func (m *Model) updateNormal(msg tea.KeyMsg) tea.Cmd {
	m.clearMessage()
	page := m.listHeight()

	if m.job != nil {
		busy := false
		switch msg.String() {
		case "esc":
			m.cancelTransfer()
			return nil
		case "q", "v", "r", "R", "d", "delete", "u":
			busy = true
		case "c", "x":
			busy = m.job.trash || m.job.renames() // the list can show items that are already gone
		case "e":
			busy = m.job.trash || m.job.rename || m.job.undo != nil // editing can change what's undone
		}
		if busy {
			m.setInfo("wait for this to finish, or press esc to stop · " + m.job.progress(m.width))
			return nil
		}
	}
	if len(m.left) > 0 {
		switch msg.String() {
		case "u", "r", "R", "e":
			// What can be undone isn't settled until these have finished.
			m.setInfo(m.left[0].left)
			return nil
		}
	}

	switch msg.String() {
	case "q":
		m.ShouldPrintPath = true
		return m.quit()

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
	case "T":
		m.startFindText()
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
		m.sizes.stopped = false
		m.recountSizes()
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
		case m.countingSizes():
			m.stopSizes()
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
		m.sortChanged()
		m.saveSettings(func(s *state.Settings) { s.Sort = m.sortMode.String() })
	case "S":
		m.reversed = !m.reversed
		m.sortChanged()
		m.saveSettings(func(s *state.Settings) { s.SortReversed = m.reversed })

	case "z":
		m.toggleSizes()

	case "n":
		m.mode = modeNewDir
		m.input.set("")

	case "f":
		m.mode = modeNewFile
		m.input.set("")

	case "r":
		if e, ok := m.selected(); ok {
			m.mode = modeRename
			m.renaming = m.selectedPath()
			m.input.set(e.Name)
			if !e.IsDir {
				m.input.selectStem()
			}
		}

	case "R":
		return m.startBulkRename()

	case "d", "delete":
		// Decide now what will be deleted, so it's exactly what's asked about.
		if m.deleting = m.pathsOf(m.targets()); len(m.deleting) > 0 {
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

func (m *Model) sortChanged() {
	m.refilter()
	msg := "sorted by " + m.sortMode.String()
	if m.reversed {
		msg += ", reversed"
	}
	m.setInfo(msg)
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

func (m *Model) updateInput(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
	case tea.KeyEnter:
		return m.submitInput()
	default:
		m.input.handle(msg)
	}
	return nil
}

// submitInput creates or renames what the prompt is about.
func (m *Model) submitInput() tea.Cmd {
	name := m.input.String()
	if err := fs.ValidateName(name); err != nil {
		m.setError(err)
		return nil // stay in input mode so the name can be fixed
	}

	switch m.mode {
	case modeNewDir:
		return m.create("folder", filepath.Join(m.CurrentPath, name), createDir)
	case modeNewFile:
		return m.create("file", filepath.Join(m.CurrentPath, name), createFile)
	}
	return m.rename(m.renaming, filepath.Join(filepath.Dir(m.renaming), name))
}

func (m *Model) create(kind, path string, create func(string) error) tea.Cmd {
	what := kind + " " + filepath.Base(path)
	t := &task{doing: "creating " + what, left: "still creating " + what + " in the background"}
	return m.runTask(t, func() taskResult {
		err := create(path)
		return func(waiting bool) tea.Cmd {
			m.sizesChanged(path)
			m.submitted(waiting, path, "created "+what, err)
			return nil
		}
	})
}

func (m *Model) rename(old, target string) tea.Cmd {
	from, to := filepath.Base(old), filepath.Base(target)
	t := &task{doing: "renaming " + from, left: "still renaming " + from + " in the background"}
	rename := renameEntry
	return m.runTask(t, func() taskResult {
		err := rename(old, target)
		var move fs.Moved
		if err == nil && old != target {
			move = fs.RecordMove(old, target)
		}
		return func(waiting bool) tea.Cmd {
			m.remember(undoRename, move)
			var cmd tea.Cmd
			if err == nil && old != target {
				m.sizesChanged(old, target)
				cmd = m.followRename(old, target)
			}
			if err == nil && m.marks[from] && m.CurrentPath == filepath.Dir(old) {
				m.mark(to) // keep it selected; the old name is dropped on reload
			}
			m.submitted(waiting, target, fmt.Sprintf("renamed %s → %s", from, to), err)
			return cmd
		}
	})
}

// submitted shows the outcome of creating or renaming what's now at path.
func (m *Model) submitted(waiting bool, path, done string, err error) {
	if err != nil {
		m.setError(errors.New(reasonFirst(err))) // the prompt is still open if the user has waited
		return
	}
	if waiting {
		m.mode = modeNormal
		m.reveal(filepath.Base(path))
	} else {
		m.refreshDue = true // don't disturb what the user is doing now
	}
	m.setInfo(done)
}

func (m *Model) updateConfirmDelete(msg tea.KeyMsg) tea.Cmd {
	m.mode = modeNormal
	m.deleteCount.cancel()
	if msg.String() != "y" && msg.String() != "Y" {
		m.setInfo("delete cancelled")
		return nil
	}
	return m.trash()
}

// tildify writes the home folder as ~.
func tildify(p string) string { return paths.Tildify(p) }
