package nui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A gesture's axis is fixed by its first few DIPs and kept: through
// events that go the other way, through its momentum, and until a pause or
// the fingers touching again after a fling start another; Shift with a
// wheel turning down is sideways.
func TestGestureAxis(t *testing.T) {
	t0 := time.Unix(1000, 0)
	at := t0
	ev := func(dx, dy float32, momentum bool, gap time.Duration) ui.InputEvent {
		at = at.Add(gap)
		return ui.InputEvent{Kind: ui.InputScroll, DX: dx, DY: dy, Precise: true, Momentum: momentum, Time: at}
	}
	step := 16 * time.Millisecond
	steps := []struct {
		name     string
		ev       ui.InputEvent
		sideways bool
	}{
		{"down starts", ev(1, 6, false, time.Second), false},
		{"a wobble sideways", ev(9, 1, false, step), false},
		{"its momentum, sideways", ev(12, 0, true, step), false},
		{"still momentum", ev(10, 2, true, step), false},
		{"fingers again, sideways", ev(8, 1, false, step), true},
		{"a turn down", ev(1, 20, false, step), true},
		{"its momentum down", ev(0, 30, true, step), true},
		{"after a pause, down", ev(0.5, 5, false, 200*time.Millisecond), false},
		{"tiny start, sideways so far", ev(1, 0.5, false, time.Second), true},
		{"then mostly down before the axis is set", ev(0.5, 3, false, step), false},
		{"set down: sideways later is down", ev(20, 0, false, step), false},
	}
	for _, s := range steps {
		// Several handlers see the same event: the answer is the same.
		got := sidewaysGesture(s.ev)
		if again := sidewaysGesture(s.ev); again != got {
			t.Errorf("%s: %v, then %v for the same event", s.name, got, again)
		}
		if got != s.sideways {
			t.Errorf("%s: sideways %v, want %v", s.name, got, s.sideways)
		}
	}
	shift := ui.InputEvent{Kind: ui.InputScroll, DY: 100, Mods: ui.Shift, Time: at.Add(time.Second)}
	if !sidewaysGesture(shift) || !shiftedWheel(shift) {
		t.Error("Shift and the wheel down is not a sideways gesture")
	}
}
