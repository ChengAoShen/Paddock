package nui_test

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// What the shell chose is where pages, dialogs and toasts open, and only
// there: each tab is a window of its own.
func TestPhoneTabChosen(t *testing.T) {
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	home, me := tester(t, a.PhoneView("/home"), 390, 844), tester(t, a.PhoneView("/me"), 390, 844)
	a.TabChosen("/me")
	a.Go("/quotas")
	a.Ask("Sure?", "Yes", func() {})
	home.Frame()
	me.Frame()
	if !me.HasText("page quotas") || !me.HasText("Sure?") || home.HasText("page quotas") || home.HasText("Sure?") {
		t.Fatalf("home %q, me %q", home.Texts()[:4], me.Texts()[:4])
	}
}

// On a phone, opening an agent from a tab's page (the Overview's Running
// card, the board, a report) shows its conversation in that tab: each
// tab has its own router, and the App's desktop router is not on screen.
func TestPhoneOpenAgentInTab(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	defer a.Close()
	tt := tester(t, a.PhoneView("/home"), 390, 844)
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
