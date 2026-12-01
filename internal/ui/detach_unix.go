//go:build unix

package ui

import (
	"os/exec"
	"syscall"
)

// detach runs cmd in a session of its own. That way, closing the terminal
// doesn't close the app it opens, and it can't draw on top of us.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
