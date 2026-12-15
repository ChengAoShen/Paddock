package memtrim

import (
	"runtime"
	"runtime/metrics"
	"testing"
	"time"
)

// Memory is given back once the heap holds more than the slack free and
// the process is quiet; never at the first look, which has no rate yet.
func TestTrimWhenQuietAndFree(t *testing.T) {
	s := []metrics.Sample{{Name: mFree}, {Name: mAllocs}}
	var last uint64
	if trim(s, &last, time.Minute, 0) {
		t.Fatal("trimmed at the first look")
	}
	garbage := make([][]byte, 0, 32)
	for range 32 {
		garbage = append(garbage, make([]byte, 1<<20))
	}
	runtime.KeepAlive(garbage)
	garbage = nil
	runtime.GC() // 32 MB free, still held
	if !trim(s, &last, time.Hour, 1<<20) {
		t.Fatal("quiet with free memory: not trimmed")
	}
	if trim(s, &last, time.Minute, 1<<62) {
		t.Fatal("trimmed under the slack")
	}
	// a burst of allocation since the last look: busy
	var keep [][]byte
	for range 200 {
		keep = append(keep, make([]byte, 1<<20))
	}
	runtime.KeepAlive(keep)
	if trim(s, &last, time.Second, 0) {
		t.Fatal("trimmed while allocating 200 MB a second")
	}
}
