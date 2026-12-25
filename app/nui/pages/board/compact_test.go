package board

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func init() {
	nui.Register(nui.PageDef{Head: "compacttl", Title: "Compact", View: func(p *nui.Page) {
		ui.Column().Style(s.Width(400), s.Height(300)).Children(func() { CompactTimeline(p, 3) })
	}})
}

// The compact timeline draws in a small box with the board never opened,
// shows the board's data, and leaves the board's own state alone.
func TestCompactTimelineStandsAlone(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/compacttl")
	tt := nuitest.Window(t, a.View, 1000, 700)
	nuitest.Want(t, tt, nui.T("Last {0} hours", 3))
	nuitest.Gone(t, tt, "Fit")
	if ts := stateOf(a).tl; ts.rng.Peek() != "" || ts.ppm.Peek() != 0 {
		t.Errorf("the compact timeline changed the board's timeline state")
	}
}
