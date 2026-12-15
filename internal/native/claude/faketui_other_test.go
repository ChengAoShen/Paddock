//go:build !darwin && !linux

package claude

import "os"

// fakeTUIMain: Save mode's tests run on macOS and Linux.
func fakeTUIMain() { os.Exit(3) }
