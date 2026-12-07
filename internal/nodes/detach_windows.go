//go:build windows

package nodes

import (
	"os/exec"
	"syscall"
)

const (
	detachedProcess        = 0x00000008
	createNewProcessGroup  = 0x00000200
	createBreakawayFromJob = 0x01000000
)

// detachAttr starts the process without a console, in its own process
// group and out of the SSH session's job (so it outlives the session).
func detachAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true,
		CreationFlags: detachedProcess | createNewProcessGroup | createBreakawayFromJob}
}

// retryDetach drops the job breakaway when the job does not allow it.
func retryDetach(cmd *exec.Cmd) bool {
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&createBreakawayFromJob == 0 {
		return false
	}
	cmd.SysProcAttr.CreationFlags &^= createBreakawayFromJob
	return true
}
