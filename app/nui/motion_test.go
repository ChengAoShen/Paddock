package nui

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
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
		tt := ui.NewTesterWith(func() {
			setShown(tc.shown)
			PulseDot(8, style.RGBA(0, 0, 255, 1), 0.3, time.Second)
		}, 100, 100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: tc.reduce}})
		tt.Frame()
		before := tt.Stats().Frames
		tt.Advance(time.Second)
		if got := tt.Stats().Frames > before+2; got != tc.moves {
			t.Errorf("%s: moves %v (%d frames in a second), want %v", tc.name, got, tt.Stats().Frames-before, tc.moves)
		}
		tt.Close()
	}
}

// A TickText changes as a drawing: once a second it is painted again with
// the new text, and nothing is made; one that outgrew its line takes the
// width it needs.
func TestTickTextRepaintsOnly(t *testing.T) {
	last, start := "", time.Time{}
	tt := ui.NewTester(func() {
		start = ui.Current().Now()
		TickText(12, style.RGBA(0, 0, 0, 1), "", func(now time.Time) (string, time.Duration) {
			last = strconv.Itoa(int(now.Sub(start).Round(time.Second) / time.Second))
			return last, NextSecond(start, now)
		})
		ui.Text("after")
	}, 200, 50)
	tt.Frame()
	before := tt.Stats()
	tt.Advance(3 * time.Second)
	after := tt.Stats()
	if after.Made != before.Made || after.Frames-before.Frames > 5 {
		t.Errorf("%d nodes made, %d frames in 3 s", after.Made-before.Made, after.Frames-before.Frames)
	}
	if last != "3" {
		t.Errorf("text %q after 3 s", last)
	}
	// Out of sight (a phone tab): painted once more, then no frames.
	tt = ui.NewTester(func() {
		setShown(func() bool { return false })
		TickText(12, style.RGBA(0, 0, 0, 1), "", func(now time.Time) (string, time.Duration) { return "x", time.Second })
	}, 200, 50)
	tt.Frame()
	if tt.FrameRequested() || tt.Timers() > 0 {
		t.Error("a tick asked for frames in a tab out of sight")
	}
}

func TestNextSecond(t *testing.T) {
	s := time.Unix(1000, 0)
	for at, want := range map[time.Duration]time.Duration{0: 500 * time.Millisecond, 400 * time.Millisecond: 100 * time.Millisecond, 600 * time.Millisecond: 900 * time.Millisecond, -300 * time.Millisecond: 800 * time.Millisecond} {
		if got := NextSecond(s, s.Add(at)) - time.Millisecond; got != want {
			t.Errorf("at %v: %v, want %v", at, got, want)
		}
	}
}
