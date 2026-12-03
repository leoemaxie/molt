//go:build windows

package runner

import (
	"os/exec"
	"syscall"
)

// hideWindow prevents a console window from appearing when the GUI runs a
// command.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
