package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// Dragging the panel's top edge up makes it taller.
func TestTerminalDockResizes(t *testing.T) {
	nui.SetLang("en")
	a, _ := newDockApp(t, "/board")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tab, ok := tt.Find("Claude Code · Backend")
	if !ok {
		t.Fatal("no tab")
	}
	grip, ok := tt.Find("Resize the terminal panel")
	if !ok {
		t.Fatalf("no grip; tab at %+v", tab)
	}
	x, y := grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Press(x, y)
	tt.Frame()
	for i := 1; i <= 10; i++ {
		tt.Move(x, y-float32(i*15))
		tt.Frame()
	}
	tt.Release(x, y-150)
	tt.Frame()
	tt.Frame()
	after, _ := tt.Find("Claude Code · Backend")
	if after.Y > tab.Y-100 {
		t.Fatalf("tab moved from %v to %v: the panel did not grow", tab.Y, after.Y)
	}
}
