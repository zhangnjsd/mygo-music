//go:build !windows

package faadproc

import "os/exec"

// hideWindow does nothing where a helper has no window to hide.
func hideWindow(*exec.Cmd) {}
