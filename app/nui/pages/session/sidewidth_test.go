package session

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/nuitest"
)

// The panel beside the conversation is dragged by its edge: wider and
// narrower, the conversation never under its least width, and the width stays
// when the panel is closed and opened again.
func TestSidePanelDrags(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	frames(tt, 3)
	id := a.Workspace().Deliverables[0].ID
	panelsOf(a).side.Set(id)
	frames(tt, 3)
	grip := func() ui.Rect {
		t.Helper()
		for _, x := range tt.AccessAll() {
			if x.Name == "Resize" {
				return x.Bounds
			}
		}
		t.Fatalf("no edge to drag: %q", tt.Texts())
		return ui.Rect{}
	}
	drag := func(by float32) float32 {
		b := grip()
		from := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
		tt.Drag(from, ui.Point{X: from.X + by, Y: from.Y})
		frames(tt, 3)
		return b.X - grip().X // how much wider
	}
	if d := drag(-200); d != 200 {
		t.Errorf("dragged 200 wider: %v", d)
	}
	nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "side-wide")
	at := grip().X
	panelsOf(a).side.Set("")
	frames(tt, 3)
	panelsOf(a).side.Set(sideChanges)
	frames(tt, 3)
	if x := grip().X; x != at {
		t.Errorf("opened again at %v, was %v", x, at)
	}
	drag(-2000)
	if conv := grip().X - 240; conv < minConv-20 {
		t.Errorf("the conversation is left %v", conv)
	}
	drag(2000)
	if w := panelsOf(a).width.Peek(); w != sideMin {
		t.Errorf("narrowest %v", w)
	}
}
