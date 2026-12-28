package nui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FingerScroll has a finger moving up or down in wrap scroll the text area
// in it, whose place is st. The toolkit gives a moving finger to the text
// area as a mouse's drag, which selects: a long draft could not be read
// through on a phone. A tap still places the caret, a held finger still
// chooses a word and the handles still move: those come first.
func FingerScroll(wrap ui.Element, st *ui.ScrollState) ui.Element {
	c := ui.Current()
	var y, from, v float32
	var at time.Time
	return wrap.DragAxis(s.Vertical).OnPointer(func(ev ui.PointerEvent) {
		if ev.Pointer != ui.PointerTouch {
			return
		}
		now := c.Now()
		switch ev.Kind {
		case ui.PointerPress:
			y, from, v, at = ev.Window.Y, ui.Untrack(st.Y), 0, now
		case ui.PointerMove:
			d := y - ev.Window.Y
			if dt := float32(now.Sub(at).Seconds()); dt > 0 {
				v = .6*v + .4*d/dt
			}
			y, at = ev.Window.Y, now
			from = max(0, min(from+d, ui.Untrack(st.MaxY)))
			st.ScrollTo(0, from)
		case ui.PointerRelease:
			// It goes on a little, as the system's text views do.
			if now.Sub(at) < 60*time.Millisecond && absf(v) > 120 {
				to := max(0, min(from+v*.25, ui.Untrack(st.MaxY)))
				st.ScrollTo(0, to, ui.Animation{Duration: 450 * time.Millisecond})
			}
		}
	})
}
