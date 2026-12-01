package ui

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/njaal0/CLIFileDirectory/internal/git"
)

func TestGitMarkers(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git isn't available")
	}
	m, dir := newTestModel(t, 1)
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	if m.syncGit() != nil {
		t.Error("status is read again without a reload")
	}

	press(m, tea.KeyCtrlR)
	m.git.stale = true
	msg := m.syncGit()().(gitLoadedMsg)
	m.Update(gitLoadedMsg{msg.id - 1, git.Status{}}) // an outdated result
	m.Update(msg)
	if m.git.status.Of("file00.txt") != git.Untracked {
		t.Fatal("no status")
	}
	m.Update(gitLoadedMsg{msg.id - 1, git.Status{}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "? ") || !m.git.status.Any() {
		t.Errorf("no marker:\n%s", v)
	}
	for _, size := range [][2]int{{120, 20}, {60, 15}, {20, 8}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, l := range strings.Split(m.View(), "\n") {
			if w := ansi.StringWidth(l); w > size[0] {
				t.Errorf("%v: width %d: %q", size, w, ansi.Strip(l))
			}
		}
	}

	m.navigate(filepath.Join(dir, "sub"), "")
	if m.git.status.Any() {
		t.Error("markers from the previous folder are still showing")
	}
}
