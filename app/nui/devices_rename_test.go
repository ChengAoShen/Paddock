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

// The sidebar's Rename… opens the Devices page's sheet for that machine.
func TestSidebarMachineRename(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if tt.HasText("This computer Studio Mac") {
		t.Fatal("sidebar still prefixes This computer")
	}
	a.Go("/devices?rename=build")
	for range 3 {
		tt.Frame()
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Build Box")
	tt.Key(0, ui.KeyEnter)
	for range 5 {
		tt.Frame()
	}
	for _, d := range a.Workspace().Devices {
		if d.ID == "build" && d.Name == "Build Box" {
			return
		}
	}
	t.Fatalf("not renamed: %q", tt.Texts())
}

func TestSidebarMachineMenu(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 1600)
	tt.Frame()
	if err := tt.RightClick("gpu-workstation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Rename…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("Rename machine") {
		t.Fatalf("no rename sheet: %q", tt.Texts())
	}
}

func TestPickSSHConfigHost(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/devices?add=ssh")
	tt := ui.NewTester(a.View, 1440, 1000)
	for range 4 {
		tt.Frame()
	}
	if err := tt.Click("studio"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for range 2 {
		tt.Frame()
	}
	if !tt.HasText("kelvin@studio.local") {
		t.Fatalf("host not filled: %q", tt.Texts())
	}
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	for _, d := range a.Workspace().Devices {
		if d.Name == "studio" && d.Address == "studio" {
			return
		}
	}
	t.Fatalf("not added by its alias: %+v", a.Workspace().Devices)
}
