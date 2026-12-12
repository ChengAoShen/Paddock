package graph

import "testing"

// A card's "Add an agent…" opens the start page under that card's agent.
func TestGraphAddAgentOpensStartPage(t *testing.T) {
	a, _, tt, s0 := newAdvisorApp(t)
	rightClickCard(t, tt, s0, "a-retry")
	if err := tt.ChooseMenuItem("Add an agent…"); err != nil {
		t.Fatalf("%v: menu %q", err, tt.Menu())
	}
	tt.Frame()
	if p, q := a.Router.Path(), a.Router.Query("parent"); p != "/new" || q != "a-retry" {
		t.Fatalf("went to %q parent %q", p, q)
	}
}
