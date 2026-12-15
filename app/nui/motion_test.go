package nui

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A working dot steps by itself (it asks for frames) unless the system
// asks for less motion, or its window is a phone tab out of sight.
func TestPulseDotStill(t *testing.T) {
	hidden := func() bool { return false }
	for _, tc := range []struct {
		name   string
		reduce bool
		shown  func() bool
		moves  bool
	}{{"shown", false, nil, true}, {"reduce motion", true, nil, false}, {"tab out of sight", false, hidden, false}} {
		view := func(c *ui.Context) {
			buildingShown = tc.shown
			PulseDot(c, 8, ui.RGBA(0, 0, 255, 1), 0.3, time.Second)
		}
		tt := ui.NewTesterWith(view, 100, 100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.reduce}})
		tt.Frame()
		if got := tt.FramePending(); got != tc.moves {
			t.Errorf("%s: asks for frames %v, want %v", tc.name, got, tc.moves)
		}
	}
	buildingShown = nil
}

// A TickText changes as a drawing: once a second it is painted again
// with the new text, and the view does not build.
func TestTickTextRepaintsOnly(t *testing.T) {
	start := time.Now()
	builds, paints := 0, 0
	var last string
	view := func(c *ui.Context) {
		builds++
		TickText(c, 12, ui.RGBA(0, 0, 0, 1), "", func(now time.Time) (string, time.Duration) {
			paints++
			last = spanSeconds(now.Sub(start))
			return last, NextSecond(start, now)
		})
	}
	tt := ui.NewTester(view, 200, 50)
	tt.Frame()
	b, p := builds, paints
	tt.Advance(3 * time.Second)
	if builds != b {
		t.Errorf("%d builds in 3 s", builds-b)
	}
	if paints-p < 3 {
		t.Errorf("%d paints in 3 s, want one a second", paints-p)
	}
	if last != "3" {
		t.Errorf("text %q after 3 s", last)
	}
	// Out of sight (a phone tab): painted once more, then no frames.
	shown := false
	tt = ui.NewTester(func(c *ui.Context) {
		buildingShown = func() bool { return shown }
		TickText(c, 12, ui.RGBA(0, 0, 0, 1), "", func(now time.Time) (string, time.Duration) { return "x", time.Second })
	}, 200, 50)
	tt.Frame()
	if tt.FramePending() {
		t.Error("a tick asked for frames in a tab out of sight")
	}
	buildingShown = nil
}

func spanSeconds(d time.Duration) string {
	return strconv.Itoa(int(d.Round(time.Second) / time.Second))
}

func TestNextSecond(t *testing.T) {
	s := time.Unix(1000, 0)
	for at, want := range map[time.Duration]time.Duration{0: 500 * time.Millisecond, 400 * time.Millisecond: 100 * time.Millisecond, 600 * time.Millisecond: 900 * time.Millisecond, -300 * time.Millisecond: 800 * time.Millisecond} {
		if got := NextSecond(s, s.Add(at)) - time.Millisecond; got != want {
			t.Errorf("at %v: %v, want %v", at, got, want)
		}
	}
}
