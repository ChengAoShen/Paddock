//go:build unix

package acp

import (
	"os/exec"
	"syscall"
)

// setGroup starts cmd in its own process group so killGroup reaches its
// children too (npx -> node, shells -> their commands).
func setGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killGroup kills cmd's process group.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}

// termGroup asks cmd's process group to exit.
func termGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	}
}

// exitSignal names the signal that ended the process, if any.
func exitSignal(ee *exec.ExitError) string {
	var ws syscall.WaitStatus
	if s, ok := ee.Sys().(syscall.WaitStatus); ok {
		ws = s
	} else {
		return ""
	}
	if ws.Signaled() {
		return ws.Signal().String()
	}
	return ""
}
