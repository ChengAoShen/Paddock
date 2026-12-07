//go:build !darwin && !linux

package fakeclaude

// raw does nothing here: the bridge's interactive-mode tests run on macOS
// and Linux.
func raw() {}
