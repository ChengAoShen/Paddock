package main

import (
	"os"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

// The soft limit on the Go heap. It was a fixed 64 MB for every build:
// below the live heap of a desktop app that hosts the Hub with several
// long conversations (hundreds of MB). Past the limit Go collects again as
// soon as a collection ends, with up to half of all cores, and the app sat
// at 230–470 % CPU with every press waiting on GC assists.
//
//   - A desktop gets a high backstop (memDesktop): under it the GC works
//     as with no limit (GOGC), it only keeps a runaway heap in check.
//   - A phone hosts no Hub and is killed for memory, so it keeps a limit
//     close to its heap, but one that follows the live heap (memLimitFor)
//     and so is never under it.
//
// GOMEMLIMIT overrides both.
const (
	memDesktop  = 1 << 30  // a desktop's backstop
	memFloor    = 64 << 20 // a phone's limit never goes below this
	memHeadroom = 32 << 20 // nor closer than this above the live heap
	memEvery    = 5 * time.Second
)

// memLimitFor is the limit for a live heap of live bytes: on a desktop the
// backstop; on a phone the live heap plus half of it again (at least
// memHeadroom), and at least memFloor.
func memLimitFor(phone bool, live uint64) int64 {
	if !phone {
		return max(memDesktop, int64(live)+memHeadroom)
	}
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
	debug.SetMemoryLimit(memLimitFor(phoneOS, 0))
	if !phoneOS {
		return
	}
	go func() {
		s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
		var last int64
		for range time.Tick(memEvery) {
			metrics.Read(s)
			if s[0].Value.Kind() != metrics.KindUint64 {
				return
			}
			if l := memLimitFor(true, s[0].Value.Uint64()); l != last {
				debug.SetMemoryLimit(l)
				last = l
			}
		}
	}()
}
