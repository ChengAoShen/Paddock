// Package proc holds the one place every child process Paddock starts
// passes through, so none of them opens a console window on Windows.
package proc

import "os/exec"

// Hide makes cmd start without a console window on Windows (a GUI-less
// Paddock would otherwise flash a CMD window per child). It keeps any
// SysProcAttr already set and is a no-op elsewhere. It returns cmd.
func Hide(cmd *exec.Cmd) *exec.Cmd {
	hide(cmd)
	return cmd
}
