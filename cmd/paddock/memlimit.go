package main

import (
	"os"
	"runtime/debug"
)

// applyDaemonMemoryDefaults uses the desktop Hub's GC settings for daemons.
func applyDaemonMemoryDefaults(command string) {
	switch command {
	case "hub", "agentd", "gateway", "serve":
	default:
		return
	}
	if _, set := os.LookupEnv("GOGC"); !set {
		debug.SetGCPercent(50)
	}
	if _, set := os.LookupEnv("GOMEMLIMIT"); !set {
		debug.SetMemoryLimit(1 << 30)
	}
}
