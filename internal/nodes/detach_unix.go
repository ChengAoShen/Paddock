//go:build !windows

package nodes

import (
	"os/exec"
	"syscall"
)

// detachAttr starts the process in a new session, away from the
// terminal or SSH connection that started it.
func detachAttr(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func retryDetach(cmd *exec.Cmd) bool { return false }
