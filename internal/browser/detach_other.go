//go:build !unix && !windows

package browser

import "os/exec"

// detach does nothing where there are no process groups (js, wasip1):
// Paddock's browser is only started on desktops.
func detach(*exec.Cmd) {}
