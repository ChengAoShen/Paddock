package board

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The compact timeline draws in a small box with the board never opened,
// shows the board's data, and leaves the board's own state alone.
func TestCompactTimelineStandsAlone(t *testing.T) {
	a, _, _ := boardAppAt(t, "en", "/settings", 1440)
	w := a.Workspace()
	if w == nil {
		t.Fatal("no workspace")
	}
	p := &nui.Page{App: a, Router: a.Router}
	before := pageStateOf(a).st.tl
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Size(400, 300).Children(func() { CompactTimeline(c, p, w, "", 3) })
	}, 400, 300)
	for range 4 {
		tt.Frame()
	}
	if !hasText(tt, nui.T("Last {0} hours", 3)) || hasText(tt, "Fit") {
		t.Errorf("compact timeline: %q", tt.Texts())
	}
	if after := pageStateOf(a).st.tl; after.rng != before.rng || after.ppm != before.ppm {
		t.Errorf("the compact timeline changed the board's timeline state")
	}
}
