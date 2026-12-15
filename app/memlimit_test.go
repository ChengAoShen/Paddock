package main

import (
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestMemLimitAboveLiveHeap(t *testing.T) {
	for _, phone := range []bool{false, true} {
		for _, live := range []uint64{0, 10 << 20, 40 << 20, 64 << 20, 200 << 20, 600 << 20, 2 << 30} {
			l := memLimitFor(phone, live)
			if l < memFloor {
				t.Errorf("phone %v, live %d MB: limit %d MB under the floor", phone, live>>20, l>>20)
			}
			// The bug was a fixed limit at or under the live heap: the GC
			// then never stops. There must always be room above it.
			if l-int64(live) < memHeadroom {
				t.Errorf("phone %v, live %d MB: limit %d MB leaves under %d MB of room", phone, live>>20, l>>20, memHeadroom>>20)
			}
		}
	}
	if got := memLimitFor(false, 200<<20); got != memDesktop {
		t.Errorf("desktop, live 200 MB: limit %d MB, want the backstop", got>>20)
	}
	if got := memLimitFor(true, 200<<20); got != 300<<20 {
		t.Errorf("phone, live 200 MB: limit %d MB, want 300", got>>20)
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
// and under memLimitFor (desktop and phone). Compare GCs/op: the old limit collects without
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
	}{{"fixed64MB", 64 << 20}, {"desktop", memLimitFor(false, live)}, {"phone", memLimitFor(true, live)}} {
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

// The phone's heap check runs every memEvery in front, and not at all in
// the background: no timer wakes the app there. Back in front it checks
// at once.
func TestMemLoopStopsInBackground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		away := make(chan bool, 1)
		var checks atomic.Int32
		var stop atomic.Bool
		go memLoop(memEvery, away, func() bool { checks.Add(1); return !stop.Load() })
		time.Sleep(3*memEvery + time.Millisecond)
		synctest.Wait()
		if n := checks.Load(); n != 3 {
			t.Fatalf("%d checks in 3 periods in front", n)
		}
		away <- true
		synctest.Wait()
		checks.Store(0)
		time.Sleep(time.Hour)
		synctest.Wait()
		if n := checks.Load(); n != 0 {
			t.Fatalf("%d checks in an hour in the background", n)
		}
		away <- false
		synctest.Wait()
		if n := checks.Load(); n != 1 {
			t.Fatalf("%d checks coming back, want 1 at once", n)
		}
		time.Sleep(memEvery + time.Millisecond)
		synctest.Wait()
		if n := checks.Load(); n != 2 {
			t.Fatalf("%d checks a period after coming back", n)
		}
		stop.Store(true) // the loop ends at its next check
		time.Sleep(memEvery)
		synctest.Wait()
	})
}
