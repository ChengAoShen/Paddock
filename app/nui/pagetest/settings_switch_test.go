//go:build !js

package pagetest

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// Every switch in Settings has a name a screen reader says: the setting
// it turns on or off.
func TestSettingsSwitchesNamed(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 4000)
	tt.Frame()
	tt.Frame()
	n := 0
	for _, e := range tt.AccessAll() {
		if e.Role != ui.RoleSwitch {
			continue
		}
		n++
		if e.Name == "" {
			t.Errorf("a switch at %v has no name", e.Bounds)
		}
	}
	if n < 5 {
		t.Fatalf("%d switches in Settings", n)
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "An agent needs approval"); !ok {
		t.Error("no switch named for approvals' notifications")
	}
}
