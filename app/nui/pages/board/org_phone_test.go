package board

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit/grid"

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
	tt := ui.NewTester(a.PhoneView("/home"), 390, 844)
	for range 4 {
		tt.Frame()
	}
	r0, ok := tt.Find(nui.T("Organization"))
	if !ok {
		t.Fatalf("no organization widget: %q", tt.Texts())
	}
	os := orgStateOf(a)
	swipe := func(dx, dy float32) {
		x, y := float32(195), r0.Y+130
		tt.FingerDown(x, y)
		tt.Advance(time.Millisecond)
		for i := 1; i <= 8; i++ {
			tt.FingerMove(x+dx*float32(i), y+dy*float32(i))
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
		tt.FingerUp(x+dx*8, y+dy*8)
		for range 30 {
			tt.Advance(16 * time.Millisecond)
		}
		tt.Frame()
	}
	swipe(-20, 0)
	if os.tx >= 0 {
		t.Errorf("a finger going sideways did not pan the stage (tx %v)", os.tx)
	}
	n0, _ := tt.Find(nui.T("Needs you"))
	ty0 := os.ty // the fitted view's, taken when the sideways pan began
	swipe(0, -20)
	if os.ty != ty0 {
		t.Errorf("a finger going up panned the stage by %v: the page's scroll was taken", os.ty-ty0)
	}
	if n1, ok := tt.Find(nui.T("Needs you")); ok && n1.Y > n0.Y-100 {
		t.Errorf("the page did not scroll: Needs you at %v, then %v", n0.Y, n1.Y)
	}
}
