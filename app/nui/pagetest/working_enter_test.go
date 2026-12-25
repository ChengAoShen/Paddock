//go:build !js

package pagetest

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// Settings choose what Enter does with a message while the agent works:
// Queue to begin with, Steer when chosen, stored with the other settings.
func TestWorkingEnterSetting(t *testing.T) {
	nui.SetLang("en")
	a, b := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("When the agent is working, Enter…") {
		t.Fatalf("no setting: %q", tt.Texts())
	}
	if got := a.Settings().WorkingEnter; got != "" {
		t.Fatalf("default %q, want queue (empty)", got)
	}
	if err := tt.Click("Steer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Settings().WorkingEnter != "steer" || b.Settings().WorkingEnter != "steer" {
		t.Fatalf("after Steer: app %q, stored %q", a.Settings().WorkingEnter, b.Settings().WorkingEnter)
	}
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Settings().WorkingEnter != "" || b.Settings().WorkingEnter != "" {
		t.Fatalf("after Queue: app %q, stored %q", a.Settings().WorkingEnter, b.Settings().WorkingEnter)
	}
}
