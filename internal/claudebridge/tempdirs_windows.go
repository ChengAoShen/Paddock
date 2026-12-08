//go:build windows

package claudebridge

import "os"

// ownedByMe: the user's temporary folder is the user's own on Windows.
func ownedByMe(os.FileInfo) bool { return true }

// alive reports whether a process pid runs.
func alive(pid int) bool {
	p, err := os.FindProcess(pid) // opens the process: fails when it is gone
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}
