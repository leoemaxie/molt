//go:build windows

package runner

import (
	"os/exec"
	"syscall"
)

// hideWindow stops console windows from flashing when the desktop app runs
// commands.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
