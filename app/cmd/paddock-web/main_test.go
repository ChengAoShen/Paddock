package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The website changes the phone frame's route from outside: the page
// follows it.
func TestPhoneFollowsTheRoute(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/home", nui.Platform{Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "web"})
	route := ui.NewSignal("/plan")
	tt := nuitest.Window(t, func() { phoneAt(a, route) }, 402, 874)
	plan := tt.Texts()
	route.Set("/me")
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Quotas", "Settings")
	route.Set("/plan")
	nuitest.Settle(tt)
	if got := tt.Texts(); len(got) != len(plan) {
		t.Errorf("back on the plan: %q, was %q", got, plan)
	}
}
