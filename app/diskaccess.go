//go:build !ios && !android

package main

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"paddock/internal/proc"
)

// Full Disk Access (nui.DiskAccess). macOS has no call that tells it: only
// an app that has it may open the system's own record of permissions, and
// trying asks nothing on the screen.

func (nuiBackend) NeedsDiskAccess() bool {
	home, err := os.UserHomeDir()
	return err == nil && runtime.GOOS == "darwin" && diskAccessRefused(filepath.Join(home, "Library/Application Support/com.apple.TCC/TCC.db"))
}

// diskAccessRefused: the file is there and may not be opened.
func diskAccessRefused(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return errors.Is(err, fs.ErrPermission)
	}
	f.Close()
	return false
}

func (nuiBackend) OpenDiskAccess() error {
	return proc.Hide(exec.Command("/usr/bin/open", "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles")).Run()
}
