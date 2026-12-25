package graph

import (
	"strings"
	"testing"

	"paddock/app/client"
)

// The sample lead's dev server, running in the background, is a small
// card under the lead with how long it runs and its last output line; its
// menu stops it, and once stopped it stays a moment, faint.
func TestGraphBackgroundTask(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
	var n *Node
	for _, x := range g.s.lay.Peek().Nodes {
		if x.Agent != nil && x.Agent.BgTask == "bg-dev" {
			n = x
		}
	}
	if n == nil || n.Agent.ParentID != "a-lead" || n.Kind != KindSub {
		t.Fatalf("no background task card under the lead: %+v", n)
	}
	centre(t, tt, g, n.ID, 1.6)
	found := false
	for _, s := range tt.Texts() {
		found = found || strings.HasPrefix(s, "Running for") && strings.Contains(s, "page reload")
	}
	if !tt.HasText("Start the web dev server") || !found {
		t.Fatalf("no task line in %q", tt.Texts())
	}
	rightClickCard(t, tt, g, n.ID)
	choose(t, tt, "Stop")
	d, _ := m.Session(t.Context(), "a-lead")
	for _, x := range d.Tasks {
		if x.ID == "bg-dev" && x.Status != client.TaskStopped {
			t.Fatalf("not stopped: %+v", x)
		}
	}
	if x := g.s.lay.Peek().ByID[n.ID]; x == nil || !x.Agent.Ended {
		t.Fatalf("the stopped task does not stay a moment, faint: %+v", x)
	}
}
