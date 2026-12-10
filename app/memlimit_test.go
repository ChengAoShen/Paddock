package main

import (
	"runtime"
	"runtime/debug"
	"testing"
)

func TestMemLimitAboveLiveHeap(t *testing.T) {
	for _, live := range []uint64{0, 10 << 20, 40 << 20, 64 << 20, 200 << 20, 600 << 20} {
		l := memLimitFor(live)
		if l < memFloor {
			t.Errorf("live %d MB: limit %d MB under the floor", live>>20, l>>20)
		}
		// The bug was a fixed limit at or under the live heap: the GC
		// then never stops. There must always be room above it.
		if l-int64(live) < memHeadroom {
			t.Errorf("live %d MB: limit %d MB leaves under %d MB of room", live>>20, l>>20, memHeadroom>>20)
		}
	}
	if got := memLimitFor(200 << 20); got != 300<<20 {
		t.Errorf("live 200 MB: limit %d MB, want 300", got>>20)
	}
}

type gcNode struct {
	next *gcNode
	b    []byte
}

var gcKeep []*gcNode
var gcSink *gcNode

// BenchmarkGCUnderLimit allocates garbage over a pointer-rich live heap of
// 128 MB, as the app hosting the Hub has, under the old fixed 64 MB limit
// and under memLimitFor. Compare GCs/op: the old limit collects without
// pause.
//
//	go test -run - -bench GCUnderLimit .
func BenchmarkGCUnderLimit(b *testing.B) {
	if testing.Short() {
		b.Skip("allocates a 128 MB heap")
	}
	const live = 128 << 20
	var prev *gcNode
	for range live / 96 {
		prev = &gcNode{next: prev, b: make([]byte, 48)}
		gcKeep = append(gcKeep, prev)
	}
	defer func() { gcKeep = nil }()
	runtime.GC()
	for _, c := range []struct {
		name  string
		limit int64
	}{{"fixed64MB", 64 << 20}, {"followsLive", memLimitFor(live)}} {
		b.Run(c.name, func(b *testing.B) {
			old := debug.SetMemoryLimit(c.limit)
			defer debug.SetMemoryLimit(old)
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			n0 := ms.NumGC
			for range b.N {
				for range 1000 { // ~100 KB of garbage
					gcSink = &gcNode{b: make([]byte, 64)}
				}
			}
			runtime.ReadMemStats(&ms)
			b.ReportMetric(float64(ms.NumGC-n0)/float64(b.N), "GCs/op")
		})
	}
}
