package soak

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
)

func TestSlope(t *testing.T) {
	x := []float64{0, 1, 2, 3, 4}
	if s := Slope(x, []float64{5, 7, 9, 11, 13}); math.Abs(s-2) > 1e-9 {
		t.Fatalf("slope %v, want 2", s)
	}
	if s := Slope(x, []float64{9, 9, 9, 9, 9}); s != 0 {
		t.Fatalf("flat slope %v", s)
	}
}

// TestCounters checks the counters the soak reads: this process's
// footprint, and that a write to disk shows in its logical writes.
func TestCounters(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the soak reads process counters on macOS only")
	}
	u0, err := ReadUsage(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if u0.Footprint == 0 || u0.Resident == 0 {
		t.Fatalf("no memory counters: %+v", u0)
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "w"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	_ = f.Sync()
	f.Close()
	u1, _ := ReadUsage(os.Getpid())
	if u1.LogicalWrites-u0.LogicalWrites < 1<<20 {
		t.Fatalf("a 1 MiB write shows as %d logical bytes", u1.LogicalWrites-u0.LogicalWrites)
	}
	if fam := Family(os.Getpid()); len(fam) == 0 || fam[0] != os.Getpid() {
		t.Fatalf("family %v", fam)
	}
}

// TestSourceFlat streams 20 agents at 1000× the normal pace through the soak
// source with a reader acting as the page (it reads the session it shows
// on every change, and the workspace), and checks the Go heap does not
// grow after warm-up and goroutines end with it.
func TestSourceFlat(t *testing.T) {
	d := 6 * time.Second
	if !testing.Short() {
		d = 30 * time.Second
	}
	g0 := runtime.NumGoroutine()
	s := sample.NewSoak(sample.SoakOptions{Agents: 20, Rate: 1000})
	ctx, cancel := context.WithCancel(context.Background())
	ch := s.Changes(ctx)
	var xs, ys []float64
	start := time.Now()
	next := start.Add(d / 4) // warm-up
	for time.Since(start) < d {
		select {
		case c := <-ch:
			switch {
			case c.Kind == "session" && c.SessionID == "a-soak1":
				if _, err := s.Session(ctx, c.SessionID); err != nil {
					t.Fatal(err)
				}
			case c.Kind == "workspace":
				_, _ = s.Workspace(ctx)
			}
		case <-time.After(time.Second):
		}
		if time.Now().After(next) {
			runtime.GC()
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			xs = append(xs, time.Since(start).Hours())
			ys = append(ys, float64(m.HeapAlloc)/mb)
			next = time.Now().Add(d / 20)
		}
	}
	events, maxItems := s.Stats()
	slope := Slope(xs, ys)
	t.Logf("%d events (%.1f h of stream at 1/s per agent), heap %.1f → %.1f MB, %d items max per session",
		events, float64(events)/20/3600, ys[0], ys[len(ys)-1], maxItems)
	// Over the run the heap may wobble by a few MB; what must not happen
	// is growth with the stream. Compare growth over the run to the heap.
	if grow := slope * xs[len(xs)-1]; grow > 0.5*ys[0]+2 {
		t.Fatalf("heap grew %.1f MB over the run (from %.1f MB)", grow, ys[0])
	}
	if maxItems > client.MaxItems*5/4+1 {
		t.Fatalf("a session holds %d items", maxItems)
	}
	cancel()
	s.Close()
	for i := 0; i < 100 && runtime.NumGoroutine() > g0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > g0 {
		t.Fatalf("%d goroutines after Close, %d before", n, g0)
	}
}

// TestApp runs a short soak against a built app: PADDOCK_SOAK_APP is its
// Paddock.app. Four minutes: three streaming at 8×, one idle.
func TestApp(t *testing.T) {
	app := os.Getenv("PADDOCK_SOAK_APP")
	if app == "" {
		t.Skip("set PADDOCK_SOAK_APP to a built Paddock.app (app/soak/run.sh builds one)")
	}
	res, err := Run(context.Background(), Config{App: app, Out: t.TempDir(), Rate: 8, Stream: 3 * time.Minute, Idle: time.Minute,
		Every: 20 * time.Second, Warmup: time.Minute, MaxSlopeMBh: 60}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + res.Report())
	if len(res.Failures) > 0 {
		t.Fatal(res.Failures)
	}
}
