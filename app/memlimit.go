package main

import (
	"os"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

// A soft limit on the Go heap (docs/archive/CONCEPTS-愿景-2026-11.md
// §13.5: the client stays under 300 MB): the GC works harder near it
// rather than letting garbage double the heap.
//
// It follows the live heap instead of being a fixed number. A fixed 64 MB
// was below the live heap of an app that hosts the Hub with several long
// conversations (hundreds of MB): past the limit Go collects again as soon
// as a collection ends, with up to half of all cores, and the app sat at
// 230–470 % CPU with every press waiting on GC assists. Here the limit is
// always the live heap plus headroom, so the GC runs at most about twice
// as often as with no limit, never continuously. GOMEMLIMIT overrides it.
const (
	memFloor    = 64 << 20 // the limit never goes below this
	memHeadroom = 32 << 20 // nor closer than this above the live heap
	memEvery    = 5 * time.Second
)

// memLimitFor is the limit for a live heap of live bytes: live plus half
// of it again (at least memHeadroom), and at least memFloor.
func memLimitFor(live uint64) int64 {
	room := live / 2
	if room < memHeadroom {
		room = memHeadroom
	}
	return max(int64(live+room), memFloor)
}

func startMemLimit() {
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	debug.SetMemoryLimit(memFloor)
	go func() {
		s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
		var last int64
		for range time.Tick(memEvery) {
			metrics.Read(s)
			if s[0].Value.Kind() != metrics.KindUint64 {
				return
			}
			if l := memLimitFor(s[0].Value.Uint64()); l != last {
				debug.SetMemoryLimit(l)
				last = l
			}
		}
	}()
}
