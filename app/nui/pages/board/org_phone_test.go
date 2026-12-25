package board

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
	"paddock/app/nui/nuitest"

	// The Overview that places the widget.
	_ "paddock/app/nui/pages/home"
)

// On a phone a finger going down over the organization widget is the
// page's: the stage does not pan with it (it swallowed the page's scroll).
// A finger going sideways still pans.
func TestPhoneOrgStageLeavesVerticalToThePage(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	st := b.Settings()
	st.Overview = &nui.OverviewLayout{Phone: []grid.Placement{
		{ID: "org", Kind: "org", W: 2, H: 3}, {ID: "needs", Kind: "needs", Y: 3, W: 2, H: 3},
		{ID: "running", Kind: "running", Y: 6, W: 2, H: 3}, {ID: "plan", Kind: "plan", Y: 9, W: 2, H: 2},
	}}
	b.SaveSettings(st)
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := nuitest.Window(t, a.PhoneView("/home"), 390, 844)
	r0, ok := tt.Find(nui.T("Organization"))
	if !ok {
		t.Fatalf("no organization widget: %q", tt.Texts())
	}
	os := orgStateOf(a)
	swipe := func(dx, dy float32) {
		at := ui.Point{X: 195, Y: r0.Y + 130}
		tt.FingerDown(at)
		for range 8 {
			at.X, at.Y = at.X+dx, at.Y+dy
			tt.FingerMove(at)
		}
		tt.FingerUp(at)
		steps(tt, 30)
	}
	swipe(-20, 0)
	was := os.view.Peek()
	if was.tx >= 0 {
		t.Errorf("a finger going sideways did not pan the stage (%+v)", was)
	}
	n0, _ := tt.Find(nui.T("Needs you"))
	swipe(0, -20)
	if now := os.view.Peek(); now != was {
		t.Errorf("a finger going up panned the stage from %+v to %+v: the page's scroll was taken", was, now)
	}
	if n1, ok := tt.Find(nui.T("Needs you")); ok && n1.Y > n0.Y-100 {
		t.Errorf("the page did not scroll: Needs you at %v, then %v", n0.Y, n1.Y)
	}
}
