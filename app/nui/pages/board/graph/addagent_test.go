package graph

import (
	"testing"

	"paddock/app/nui/nuitest"
)

// A card's "Add an agent…" opens the "＋ New" menu under that card's
// agent, beside the card.
func TestGraphAddAgentOpensStartPage(t *testing.T) {
	a, _, tt, g := newAdvisorApp(t)
	rightClickCard(t, tt, g, "a-retry")
	choose(t, tt, "Add an agent…")
	if p := a.Router.Path(); p != "/board" {
		t.Fatalf("went to %q", p)
	}
	nuitest.Want(t, tt, "Add an agent", "It works under Coordinator and reports to it")
	card, title := g.s.rows["a-retry"].Bounds(), "It works under Coordinator and reports to it"
	if r, _ := tt.Find(title); r.X < card.X-10 || r.X > card.X+card.W || r.Y < card.Y-700 || r.Y > card.Y+card.H+700 {
		t.Errorf("the menu at %+v, the card at %+v", r, card)
	}
}

// A card's "Add to plan…" opens a new plan going to that agent.
func TestGraphAddToPlan(t *testing.T) {
	a, _, tt, g := newAdvisorApp(t)
	rightClickCard(t, tt, g, "a-retry")
	choose(t, tt, "Add to plan…")
	if p := a.Router.Path(); p != "/plan" {
		t.Fatalf("went to %q", p)
	}
}
