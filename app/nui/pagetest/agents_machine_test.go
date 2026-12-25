//go:build !js

package pagetest

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The Agent programs page is one layout, the programs of the machine
// picked at the top right: this machine first, another one's with its own
// versions, and an install acting on it.
func TestAgentsMachinePicker(t *testing.T) {
	nui.SetLang("en")
	a, src := newResApp(t, "/agents", nui.Platform{})
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	settle(tt)
	// This machine, the Hub, with its tags; no old Machines switch.
	for _, s := range []string{"Studio Mac", "This machine", "Hub", "For new conversations", "Also on:", "build-server"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("Unknown") {
		t.Errorf("the old Machines mode shows: %q", tt.Texts())
	}
	// Also on (in Claude Code's panel) switches the picker to build-server.
	if err := tt.Click("build-server"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, s := range []string{"0.61.2", "1.0.92", "Not installed", "Qwen Code"} {
		if !tt.HasText(s) {
			t.Errorf("build-server: no %q in %q", s, tt.Texts())
		}
	}
	if tt.HasText("For new conversations") || tt.HasText("Quota pool") || tt.HasText("Set up") {
		t.Errorf("the Hub's settings show for another machine: %q", tt.Texts())
	}
	has := func(dev, id string) bool {
		w, _ := src.Workspace(context.Background())
		for _, d := range w.Devices {
			if d.ID == dev {
				for _, x := range d.Installs {
					if x.ID == id {
						return x.Installed
					}
				}
			}
		}
		return false
	}
	if has("build", "antigravity") {
		t.Fatal("the sample's build server has Antigravity already")
	}
	// Antigravity's Install: on the build server.
	if err := tt.Click("Antigravity CLI"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := clickButton(tt, "Install"); err != nil {
		t.Fatal(err)
	}
	for range 400 {
		tt.Frame()
		if has("build", "antigravity") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !has("build", "antigravity") {
		t.Fatalf("not installed on the build server: %q", tt.Texts())
	}
	settle(tt)
	if !tt.HasText("1.0.0") {
		t.Errorf("the new version does not show: %q", tt.Texts())
	}
	if tt.HasText("Apply") {
		t.Error("an install on a node opens the Hub's setup")
	}
	// The dropdown lists every machine, the offline one marked.
	if err := tt.Click("build-server"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, s := range []string{"Studio Mac", "gpu-workstation", "Offline"} {
		if !tt.HasText(s) {
			t.Errorf("menu: no %q in %q", s, tt.Texts())
		}
	}
	// Back to this machine through the menu.
	if err := tt.Click("Studio Mac"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("For new conversations") {
		t.Errorf("this machine's programs: %q", tt.Texts())
	}
}

// A phone has the picker as the first row, and the same list under it.
func TestAgentsMachinePhone(t *testing.T) {
	nui.SetLang("en")
	a, _ := newResApp(t, "/agents", nui.Platform{Phone: true})
	tt := ui.NewTester(a.PhoneView("/agents"), 402, 874)
	tt.Frame()
	settle(tt)
	for _, s := range []string{"Studio Mac", "This machine", "Hub", "Claude Code"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	texts := strings.Join(tt.Texts(), "\n")
	if strings.Index(texts, "Studio Mac") > strings.Index(texts, "Claude Code") {
		t.Errorf("the picker is not the first row: %q", texts)
	}
}

// clickButton clicks the button named name (not a text that says it).
func clickButton(tt *ui.Tester, name string) error {
	for _, e := range tt.AccessAll() {
		if e.Role == ui.RoleButton && e.Name == name {
			b := e.Bounds
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			tt.Frame()
			return nil
		}
	}
	return fmt.Errorf("no button %q in %q", name, tt.Texts())
}
