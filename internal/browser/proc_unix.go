//go:build unix

package browser

import (
	"errors"
	"syscall"
)

// processRuns reports whether a process pid runs.
func processRuns(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
