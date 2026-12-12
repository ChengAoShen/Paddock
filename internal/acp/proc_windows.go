package acp

import (
	"os/exec"

	"paddock/internal/proc"
)

func setGroup(cmd *exec.Cmd) {}

func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil && proc.KillTree(cmd.Process.Pid) != nil {
		_ = cmd.Process.Kill()
	}
}

func termGroup(cmd *exec.Cmd) { killGroup(cmd) }

func exitSignal(ee *exec.ExitError) string { return "" }
