//go:build !darwin && !linux

package claudebridge

// physicalMemory is unknown here: the cap is maxRunsFor's fallback.
func physicalMemory() uint64 { return 0 }
