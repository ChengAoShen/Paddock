package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// On a phone, opening an agent from a tab's page (the Overview's Running
// card, the board, a report) shows its conversation in that tab: each
// tab has its own router, and the App's desktop router is not on screen.
func TestPhoneOpenAgentInTab(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.PhoneView("/home"), 390, 844)
	tt.Frame()
	tt.Frame()
	w := a.Workspace()
	if w == nil || len(w.Agents) == 0 {
		t.Fatal("no sample agents")
	}
	ag := w.Agents[0]
	before := a.Router.Path()
	nui.OpenAgentID(a, ag.ID, false)
	tt.Frame()
	tt.Frame()
	if a.Router.Path() != before {
		t.Errorf("the desktop router moved to %q", a.Router.Path())
	}
	if tt.HasText("Overview") && !tt.HasText(ag.Name) {
		t.Errorf("the tab still shows the Overview, not %q: %q", ag.Name, tt.Texts())
	}
}

// A phone paired from the Me tab (or a scanned link) while the welcome
// showed is onboarded (phoneShell.paired saves it): the welcome page then
// leaves for the Overview instead of staying up.
func TestPhoneWelcomeLeavesOnceOnboarded(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/onboarding", Sync: true})
	defer a.Close()
	a.SaveSettings(func(s *nui.Settings) { s.Onboarded = false })
	tt := ui.NewTester(a.PhoneView("/onboarding"), 390, 844)
	for range 3 {
		tt.Frame()
	}
	if tt.HasText("Overview") {
		t.Fatalf("the welcome did not show: %q", tt.Texts())
	}
	a.SaveSettings(func(s *nui.Settings) { s.Onboarded = true })
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("Overview") {
		t.Errorf("the welcome stayed up: %q", tt.Texts())
	}
}
