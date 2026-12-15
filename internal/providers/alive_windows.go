//go:build windows

package providers

import "os"

// processAlive reports whether a process pid runs.
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid) // opens the process: fails when it is gone
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}
