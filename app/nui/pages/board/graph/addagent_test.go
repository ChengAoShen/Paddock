package graph

import (
	"testing"

	"paddock/app/nui/newmenu"
)

// A card's "Add an agent…" opens the "＋ New" menu under that card's
// agent, over the board.
func TestGraphAddAgentOpensStartPage(t *testing.T) {
	a, _, tt, s0 := newAdvisorApp(t)
	rightClickCard(t, tt, s0, "a-retry")
	if err := tt.ChooseMenuItem("Add an agent…"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if p := a.Router.Path(); p != "/board" {
		t.Fatalf("went to %q", p)
	}
	if !newmenu.IsOpen(a) || !tt.HasText("Add an agent") || !tt.HasText("It works under Coordinator and reports to it") {
		t.Fatalf("the menu did not open under it: %q", tt.Texts())
	}
}

// A card's "Add to plan…" opens a new plan going to that agent.
func TestGraphAddToPlan(t *testing.T) {
	a, _, tt, s0 := newAdvisorApp(t)
	rightClickCard(t, tt, s0, "a-retry")
	if err := tt.ChooseMenuItem("Add to plan…"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if p := a.Router.Path(); p != "/plan" {
		t.Fatalf("went to %q", p)
	}
}
