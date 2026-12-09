package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// A page with a column limit (Settings' 760) sits in the middle of a wide
// window, not against the sidebar.
func TestSettingsColumnCentred(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1800, 1200)
	for range 3 {
		tt.Frame()
	}
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "An agent needs approval")
	if !ok {
		t.Fatal("no switch in Settings")
	}
	left, right := float32(1e9), float32(0)
	for _, e := range tt.AccessAll() {
		b := e.Bounds
		if b.W <= 0 || b.W >= 1500 || b.X < 200 || b.Y < 50 {
			continue // the window, the panel and the sidebar
		}
		left, right = min(left, b.X), max(right, b.X+b.W)
	}
	if mid := (left + right) / 2; mid < 900 {
		t.Errorf("Settings spans %v..%v (switch at %v): its middle %v is not in the window's centre", left, right, sw.Bounds, mid)
	}
}
