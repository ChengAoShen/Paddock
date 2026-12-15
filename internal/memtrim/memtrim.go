// Package memtrim gives the Go heap's free memory back to the system
// after a burst of work.
//
// Go keeps the heap it grew to for a while after the work that grew it
// (opening a long conversation, a Hub reading its logs at start) and
// returns it slowly; the system counts what it keeps as the process's
// own (Activity Monitor's memory, the physical footprint). On a Hub that
// had folded a long conversation, 10–16 MB stayed held over a live heap
// of 4 MB, twenty minutes later. Start returns it once the heap has been
// quiet for a while (docs/CODE.md, "Memory").
package memtrim

import (
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"time"
)

// Every and Slack are what Start uses: it looks every Every, and gives
// back when more than Slack bytes are free and still held.
const (
	Every = time.Minute
	Slack = 8 << 20
)

const (
	mFree     = "/memory/classes/heap/free:bytes" // free, still held
	mAllocs   = "/gc/heap/allocs:bytes"           // allocated in all
	quietRate = 1 << 20                           // bytes a second: quiet below it
)

// Start looks every Every and returns the heap's free memory to the
// system (debug.FreeOSMemory: a collection, then the free pages given
// back) when more than Slack bytes are held free and the process
// allocated less than 1 MB a second since the last look: never in the
// middle of work, where the memory is about to be used again. Calls
// after the first do nothing.
func Start() { once.Do(func() { go loop(Every, Slack) }) }

var once sync.Once

func loop(every time.Duration, slack uint64) {
	s := []metrics.Sample{{Name: mFree}, {Name: mAllocs}}
	var lastAllocs uint64
	for range time.Tick(every) {
		if trim(s, &lastAllocs, every, slack) {
			debug.FreeOSMemory()
		}
	}
}

// trim reads the samples and says whether to give memory back.
func trim(s []metrics.Sample, lastAllocs *uint64, every time.Duration, slack uint64) bool {
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 || s[1].Value.Kind() != metrics.KindUint64 {
		return false
	}
	free, allocs := s[0].Value.Uint64(), s[1].Value.Uint64()
	rate := float64(allocs-*lastAllocs) / every.Seconds()
	first := *lastAllocs == 0
	*lastAllocs = allocs
	return !first && free > slack && rate < quietRate
}
