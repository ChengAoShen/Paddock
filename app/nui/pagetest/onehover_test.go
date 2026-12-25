//go:build !js

package pagetest

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A sidebar row's card gives way to the tooltip of a button in the row:
// the innermost alone shows.
func TestSidebarOneHoverCard(t *testing.T) {
	_, tt := newMenuApp(t, "/settings")
	rest := func(r ui.Rect) {
		tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
		for range 60 {
			tt.Advance(20 * time.Millisecond)
		}
	}
	var row ui.Rect
	for _, x := range tt.AccessAll() {
		if x.Name == "Backend" && x.Bounds.X < 260 && row.W == 0 {
			row = x.Bounds
		}
	}
	if row.W == 0 {
		t.Fatalf("no row: %q", tt.Texts())
	}
	const card = "Codex · Named by its lead"
	rest(ui.Rect{X: row.X, Y: row.Y, W: 80, H: row.H})
	if !tt.HasText(card) {
		t.Fatalf("no card by the row: %q", tt.Texts())
	}
	rest(ui.Rect{X: row.X + row.W - 44, Y: row.Y, W: 18, H: row.H}) // its ⋯
	if tt.HasText(card) {
		t.Error("the row's card shows with its button's tooltip")
	}
}
