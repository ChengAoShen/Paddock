//go:build !js

package pagetest

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// Settings does not sit against the sidebar with empty room at its right
// in a wide window: it fills its panel as the other pages do (its title
// starts where theirs do: TestPageHeadsLineUp).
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
