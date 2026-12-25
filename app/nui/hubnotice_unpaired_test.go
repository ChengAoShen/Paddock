package nui_test

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A phone not paired yet has no Hub to be away: its welcome said "Cannot
// reach this machine's Hub" (0.0.27's simulator walk).
func TestNoHubNoNotice(t *testing.T) {
	a, _ := nuitest.App(t, sample.NewEmpty(), "en", "/home", nui.Platform{Phone: true, ShellVersion: "test"})
	nuitest.Settle(nuitest.Window(t, a.PhoneView("/home"), 402, 874))
	if w := a.Workspace(); w == nil || w.Source != "none" || a.HubUnreachable() {
		t.Fatalf("unpaired %+v: unreachable %v", w, a.HubUnreachable())
	}
}
