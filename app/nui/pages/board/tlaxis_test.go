package board

import (
	"math"
	"testing"
	"time"
)

const msMin = 60e3

// A one-minute burst a week ago and a burst just now, in a week-wide
// view 1000 px wide: the idle days between compress to a break, and the
// minute is a bar a person can see, not a 3 px sliver.
func TestAxisKeepsAShortBurstVisible(t *testing.T) {
	now := float64(time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC).UnixMilli())
	t0 := now - 7*24*60*msMin
	burst := [2]float64{t0 + 30*msMin, t0 + 31*msMin}
	recent := [2]float64{now - 10*msMin, now - 2*msMin}
	segs := tlSegments([][2]float64{burst, recent}, t0, now)
	if len(segs) < 2 {
		t.Fatalf("no break in a week of nothing: %v", segs)
	}
	ax := newAxis(segs, fitK(segs, 1000))
	if w := ax.width(); math.Abs(float64(w-1000)) > 0.5 {
		t.Errorf("fit fills %v px, want 1000", w)
	}
	if bw := ax.x(burst[1]) - ax.x(burst[0]); bw < 8 {
		t.Errorf("the minute's burst is %.1f px wide", bw)
	}
	// Uncompressed, the same minute would have been a sliver.
	if plain := float32(1000 * msMin / (now - t0)); plain >= 1 {
		t.Fatalf("the test's premise: %.2f px", plain)
	}
	if n := len(ax.breaks()); n != len(segs)-1 {
		t.Errorf("%d breaks for %d stretches", n, len(segs))
	}
}

// x is increasing, and time is its inverse, in stretches and in breaks.
func TestAxisRoundTrip(t *testing.T) {
	now := 1e12
	t0 := now - 24*60*msMin
	segs := tlSegments([][2]float64{{t0 + 60*msMin, t0 + 70*msMin}, {now - 30*msMin, now - 20*msMin}}, t0, now)
	for _, k := range []float64{fitK(segs, 800), fitK(segs, 800) * 7} {
		ax := newAxis(segs, k)
		prev := float32(math.Inf(-1))
		for ms := t0 - 10*msMin; ms <= now+10*msMin; ms += 7 * msMin {
			x := ax.x(ms)
			if x < prev {
				t.Fatalf("x goes back at %v: %v < %v", ms, x, prev)
			}
			prev = x
			if back := ax.time(x); math.Abs(back-ms) > 1/k { // within a pixel (x is float32)
				t.Fatalf("time(x(%v)) = %v", ms, back)
			}
		}
	}
}

// Activity closer together than the gap threshold stays one stretch;
// the stretches hold still while now moves on by seconds.
func TestAxisSegmentsAreStable(t *testing.T) {
	now := 1e12
	t0 := now - 2*60*msMin
	acts := [][2]float64{{t0 + 10*msMin, t0 + 12*msMin}, {t0 + 15*msMin, t0 + 16*msMin}}
	a := tlSegments(acts, t0, now)
	if len(a) != 2 {
		t.Fatalf("want the burst and now: %v", a)
	}
	b := tlSegments(acts, t0, now+20e3)
	if a[0] != b[0] {
		t.Errorf("the first stretch moved with now: %v → %v", a[0], b[0])
	}
}

// Ticks never sit closer than the gap asked for, across breaks too, and
// the first one after a break to another day says its date.
func TestAxisTicks(t *testing.T) {
	loc := time.UTC
	now := float64(time.Date(2026, 12, 12, 9, 0, 0, 0, loc).UnixMilli())
	t0 := now - 3*24*60*msMin
	segs := tlSegments([][2]float64{{t0 + 60*msMin, t0 + 90*msMin}}, t0, now)
	ax := newAxis(segs, fitK(segs, 900))
	same := func(a, b float64) bool {
		ya, ma, da := time.UnixMilli(int64(a)).In(loc).Date()
		yb, mb, db := time.UnixMilli(int64(b)).In(loc).Date()
		return ya == yb && ma == mb && da == db
	}
	ticks := ax.ticks(15*msMin, 0, 0, 60, same)
	if len(ticks) < 2 {
		t.Fatalf("ticks: %v", ticks)
	}
	dated := false
	for i := 1; i < len(ticks); i++ {
		if ticks[i].x-ticks[i-1].x < 60 {
			t.Errorf("ticks %v and %v too close", ticks[i-1], ticks[i])
		}
		dated = dated || ticks[i].dated
	}
	if !dated {
		t.Errorf("no tick after the break says its date: %v", ticks)
	}
}
