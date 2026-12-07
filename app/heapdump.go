package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"time"
)

// dumpHeaps writes a heap profile to PADDOCK_HEAPDIR every 10 minutes
// (heap-<minute>.pb.gz), for the soak test to find what grows. Unset, it
// does nothing.
func dumpHeaps() {
	dir := os.Getenv("PADDOCK_HEAPDIR")
	if dir == "" {
		return
	}
	every := 10 * time.Minute
	if v, err := time.ParseDuration(os.Getenv("PADDOCK_HEAPEVERY")); err == nil && v > 0 {
		every = v
	}
	_ = os.MkdirAll(dir, 0o755)
	start := time.Now()
	go func() {
		for range time.Tick(every) {
			runtime.GC()
			name := filepath.Join(dir, fmt.Sprintf("heap-%03d.pb.gz", int(time.Since(start).Minutes())))
			f, err := os.Create(name)
			if err != nil {
				log.Printf("heap profile: %v", err)
				return
			}
			_ = pprof.Lookup("heap").WriteTo(f, 0)
			_ = f.Close()
		}
	}()
}
