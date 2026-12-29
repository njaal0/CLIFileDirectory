package ui

import (
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/paths"
)

// task is a quick action on the disk, such as a rename, that is done in the
// background so that a disk that has stopped responding can't freeze the app.
// Unlike a folder load, it can't be stopped once it has started. The user can
// only stop waiting for it.
type task struct {
	doing string // shown while waiting
	left  string // shown when the user stops waiting
	drops bool   // nothing comes of it if the user stops waiting
}

// taskResult updates the model with what a task did. waiting is false if the
// user has moved on since, and may be anywhere in the app.
type taskResult func(waiting bool) tea.Cmd

type taskDoneMsg struct {
	task   *task
	result taskResult
}

// runTask runs work, which must not touch the model. Like loadDir, it has
// usually finished when runTask returns, but not if the disk is slow.
func (m *Model) runTask(t *task, work func() taskResult) tea.Cmd {
	m.task = t
	done := make(chan taskResult, 1)
	go func() { done <- work() }()

	timeout := time.NewTimer(loadPatience)
	defer timeout.Stop()
	select {
	case result := <-done:
		return m.taskDone(taskDoneMsg{t, result})
	case <-timeout.C:
		return func() tea.Msg { return taskDoneMsg{t, <-done} }
	}
}

func (m *Model) taskDone(msg taskDoneMsg) tea.Cmd {
	waiting := m.task == msg.task
	if waiting {
		m.task = nil
	}
	m.left = slices.DeleteFunc(m.left, func(t *task) bool { return t == msg.task })
	return msg.result(waiting && !m.quitAfterJob)
}

// updateTask handles keys while waiting for a task. Most are ignored, since
// they could be meant for what the screen shows afterwards.
func (m *Model) updateTask(msg tea.KeyMsg) {
	if msg.Type == tea.KeyEsc {
		m.setInfo(m.task.left)
		if !m.task.drops {
			m.left = append(m.left, m.task)
		}
		m.task = nil
		m.mode = modeNormal
	}
}

// progress fits in width by shortening the name, so that the key stays visible.
func (t *task) progress(width int) string {
	const hint = "… · esc stops waiting"
	return ansi.Truncate(paths.Printable(t.doing), max(0, width-ansi.StringWidth(hint)), "") + hint
}
