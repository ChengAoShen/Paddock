package board

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The board's toolbar floats over the top of its section: the columns and
// the timeline start below it, at 1000 wide as at 1440 (at 1000 the
// columns' cards scrolled under it), in both languages.
func TestToolbarCoversNoCards(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		for _, v := range []struct{ view, first string }{{"columns", "Needs you"}, {"timeline", "Paddock"}} {
			for _, wd := range []float32{1000, 1440} {
				m := sample.New(false)
				a, _ := nuitest.App(t, m, lang, "/board?view="+v.view)
				tt := nuitest.Window(t, a.View, wd, 800)
				bar, ok := tt.Find(nui.T("Board"))
				first, ok2 := tt.Find(nui.T(v.first))
				if !ok || !ok2 {
					t.Fatalf("%s %s %v: no bar or no %q: %q", lang, v.view, wd, v.first, tt.Texts())
				}
				if bar.H > barH+1 {
					t.Errorf("%s %s %v: the bar grew to %v", lang, v.view, wd, bar.H)
				}
				if v.view == "timeline" { // the sidebar's project has the same name
					continue
				}
				if first.Y < bar.Y+bar.H {
					t.Errorf("%s %s %v: %q at %+v is under the bar %+v", lang, v.view, wd, v.first, first, bar)
				}
				// Scrolled up, a card goes out of sight at the bar's lower
				// edge, not under the bar (what is found is clipped to what
				// shows).
				tt.Scroll(ui.Point{X: first.X + 20, Y: 400}, 0, 150)
				nuitest.Settle(tt)
				for _, x := range tt.AccessAll() {
					if x.Name == workspace(t, m).Tasks[0].Title && x.Bounds.H > 0 && x.Bounds.X > bar.X && x.Bounds.Y < bar.Y+bar.H-0.5 {
						t.Errorf("%s %v: scrolled, the card at %+v shows under the bar %+v", lang, wd, x.Bounds, bar)
					}
				}
			}
		}
	}
}

// The bar folds no further than it must and never overflows, at any width,
// and unfolds again as the room comes back.
func TestToolbarFoldsToItsWidth(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		for _, name := range []string{"graph", "timeline", "columns"} {
			a, _ := nuitest.App(t, sample.New(false), lang, "/board?view="+name)
			tt := nuitest.Window(t, a.View, 1900, 800)
			// wide checks that nothing sticks out, and says whether the
			// views show their words.
			wide := func() bool {
				bar, _ := tt.Find(nui.T("Board"))
				var view ui.Rect
				for _, x := range tt.AccessAll() {
					r := x.UnclippedBounds
					if r.Y < bar.Y || r.Y+r.H > bar.Y+bar.H || r.X < bar.X || r.X > bar.X+bar.W {
						continue // another part of the window
					}
					if r.X+r.W > bar.X+bar.W+0.5 {
						t.Errorf("%s %s: %q ends at %v, the bar at %v", lang, name, x.Name, r.X+r.W, bar.X+bar.W)
					}
					if x.Name == nui.T("Columns") {
						view = r
					}
				}
				return view.W > 50
			}
			if !wide() {
				t.Errorf("%s %s: folded at 1900", lang, name)
			}
			for w := float32(1700); w >= 1000; w -= 100 {
				tt.Resize(w, 800)
				nuitest.Settle(tt)
				wide()
			}
			tt.Resize(1900, 800)
			nuitest.Settle(tt)
			if !wide() {
				t.Errorf("%s %s: does not unfold", lang, name)
			}
		}
	}
}
