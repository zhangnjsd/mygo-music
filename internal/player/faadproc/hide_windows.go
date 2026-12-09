//go:build windows

package faadproc

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a console-subsystem helper from flashing a window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
