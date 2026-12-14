package library

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// gesture sends a touchpad's gesture with the pointer at (x, y): n events
// of dx, dy 16 ms apart, a frame after each, then a pause that ends it.
func gesture(tt *ui.Tester, x, y, dx, dy float32, n int) {
	for range n {
		tt.Advance(16 * time.Millisecond)
		tt.Scroll(x, y, dx, dy)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
}

// rowTexts are the texts on the row of r, right of it, and where they are.
func rowTexts(tt *ui.Tester, r ui.Rect) map[string]ui.Rect {
	out := map[string]ui.Rect{}
	for _, a := range tt.AccessAll() {
		b := a.Bounds
		if a.Name != "" && b.W > 0 && b.X > r.X+r.W+40 && b.Y > r.Y-4 && b.Y < r.Y+4 {
			out[a.Name] = b
		}
	}
	return out
}

// Over a row of Extensions' cards, a gesture down (with a little sideways
// motion) scrolls the page and leaves the row; a sideways one scrolls the
// row and not the page.
func TestExtensionsRowKeepsTheAxis(t *testing.T) {
	_, tt := extApp(t, "/library?tab=skill", nil)
	r, ok := tt.Find("superpowers")
	if !ok {
		t.Fatalf("no superpowers: %q", tt.Texts())
	}
	right := rowTexts(tt, r)
	if len(right) == 0 {
		t.Fatal("nothing on the row right of superpowers")
	}
	gesture(tt, r.X+10, r.Y+r.H/2, 3, 12, 5)
	down, _ := tt.Find("superpowers")
	if down.X != r.X || down.Y > r.Y-40 {
		t.Fatalf("a gesture down: superpowers at %v, was %v", down, r)
	}
	gesture(tt, down.X+10, down.Y+down.H/2, -3, -12, 5)
	back, _ := tt.Find("superpowers")
	if back != r {
		t.Fatalf("a gesture up: superpowers at %v, was %v", back, r)
	}
	gesture(tt, r.X+10, r.Y+r.H/2, 40, 3, 5)
	moved := 0
	for name, was := range right {
		if now, ok := tt.Find(name); ok && now.Y == was.Y && now.X < was.X-100 {
			moved++
		} else if ok && now.Y != was.Y {
			t.Errorf("a sideways gesture moved the page: %q at %v, was %v", name, now, was)
		}
	}
	if moved == 0 {
		t.Fatalf("a sideways gesture left the row: %v", right)
	}
}
