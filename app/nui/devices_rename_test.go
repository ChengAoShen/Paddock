package nui_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// Right-clicking a machine renames it.
func TestDeviceRightClickRenames(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/devices")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.RightClick("build-server"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Rename…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Desk Mac")
	tt.Key(0, ui.KeyEnter)
	for range 5 {
		tt.Frame()
	}
	found := false
	for _, d := range a.Workspace().Devices {
		if d.Name == "Desk Mac" && d.ID == "build" {
			found = true
		}
	}
	if !found || !strings.Contains(strings.Join(tt.Texts(), "\n"), "Desk Mac") {
		t.Fatalf("not renamed: %q", tt.Texts())
	}
}
