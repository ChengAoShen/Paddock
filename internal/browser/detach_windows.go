package browser

import (
	"os/exec"
	"syscall"
)

// detach starts the browser apart from Paddock's console and process
// group, so that it outlives Paddock and the agent that asked for it.
func detach(cmd *exec.Cmd) {
	const detachedProcess, newProcessGroup = 0x00000008, 0x00000200
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | newProcessGroup}
}
