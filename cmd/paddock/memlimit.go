package main

import (
	"os"
	"runtime/debug"

	"paddock/internal/memtrim"
)

// applyDaemonMemoryDefaults uses the desktop Hub's GC settings for the
// services, and gives the heap's free memory back to the system once a
// burst of work is over (memtrim).
func applyDaemonMemoryDefaults() {
	if _, set := os.LookupEnv("GOGC"); !set {
		debug.SetGCPercent(50)
	}
	if _, set := os.LookupEnv("GOMEMLIMIT"); !set {
		debug.SetMemoryLimit(1 << 30)
	}
	memtrim.Start()
}
