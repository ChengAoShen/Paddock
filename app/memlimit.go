package main

import (
	"os"
	"runtime/debug"
	"runtime/metrics"
	"time"

	"github.com/egoist/mygo"

	"paddock/internal/memtrim"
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
//
// A desktop also collects at GOGC=50 (desktopGOGC), not Go's 100: the heap
// then grows to 1.5 times what is live between collections, not twice. A
// model of the app (100 MB live, 45–90 MB/s of short-lived frame garbage)
// held 160 MB of heap instead of 210, and with 300 MB live 450–475 MB
// instead of 530–615, for 1–3 % of one core in GC
// (release/research/PERF-MEMORY-0.0.14.md). GOGC overrides it.
const desktopGOGC = 50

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
	memtrim.Start() // the heap's free memory back to the system after a burst
	if !phoneOS && os.Getenv("GOGC") == "" {
		debug.SetGCPercent(desktopGOGC)
	}
	if os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	debug.SetMemoryLimit(memLimitFor(phoneOS, 0))
	if !phoneOS {
		return
	}
	// In the background (the system suspends the app: mygo.Power) the
	// heap hardly moves: the check waits until the app is back.
	away := make(chan bool, 1)
	tell := func(v bool) {
		select {
		case <-away:
		default:
		}
		away <- v
	}
	mygo.Power.OnSuspend(func() { tell(true) })
	mygo.Power.OnResume(func() { tell(false) })
	go memLoop(memEvery, away, func() bool {
		s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
		metrics.Read(s)
		if s[0].Value.Kind() != metrics.KindUint64 {
			return false
		}
		if l := memLimitFor(true, s[0].Value.Uint64()); l != memLast {
			debug.SetMemoryLimit(l)
			memLast = l
		}
		return true
	})
}

// memLast is the limit memLoop's check set last.
var memLast int64

// memLoop runs check every period until it returns false; while away
// says true (the app in the background) it waits, with no timer, for
// false, and checks at once then.
func memLoop(every time.Duration, away <-chan bool, check func() bool) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case a := <-away:
			for a {
				t.Stop()
				a = <-away
			}
			t.Reset(every)
		}
		if !check() {
			return
		}
	}
}
