//go:build !windows

package browser

import (
	"os/exec"
	"syscall"
)

// detach starts the browser in a process group of its own, so that it
// outlives Paddock and the agent that asked for it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
