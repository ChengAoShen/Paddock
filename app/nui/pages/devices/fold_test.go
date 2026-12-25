package devices

import (
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// Adding a machine, over SSH or with a code: the form and the command
// show, the explanations fold behind How it works.
func TestAddMachineDialogsFold(t *testing.T) {
	a, _, tt := netApp(t, sample.New(false), false)
	a.Go("/devices?add=ssh")
	nuitest.Settle(tt)
	if !tt.HasText("Host") || !tt.HasText("How it works") || tt.HasText("It joins this network and runs agents for the Hub") {
		t.Fatalf("add over SSH: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "How it works")
	nuitest.Settle(tt)
	if !tt.HasText("It joins this network and runs agents for the Hub") {
		t.Fatalf("not unfolded: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Invite it with a code")
	nuitest.Settle(tt)
	if !tt.HasText("Run this on the machine to add") || !tt.HasText("paddock hub join") || !tt.HasText("Works once") ||
		tt.HasText("For a machine this one cannot reach") {
		t.Fatalf("invite: %q", tt.Texts())
	}
}
