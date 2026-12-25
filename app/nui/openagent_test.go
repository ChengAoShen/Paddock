package nui_test

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// OpenAgent opens an agent's own conversation; an in-program sub-agent's
// is its parent's, asked to show the sub-agent's card once.
func TestOpenAgentOneWay(t *testing.T) {
	a, _ := newApp(t, "/")
	nui.OpenAgent(a, client.Agent{ID: "w1", Role: client.RoleWorker}, false)
	if got := a.Router.Path(); got != "/session/w1" {
		t.Errorf("worker opened %q", got)
	}
	nui.OpenAgent(a, client.Agent{ID: "s1", Role: client.RoleSubagent, ParentID: "w1"}, false)
	if got := a.Router.Path(); got != "/session/w1" {
		t.Errorf("sub-agent opened %q, want its parent", got)
	}
	if got := a.SubSeek("w1"); got != "s1" {
		t.Errorf("parent was not asked to show the sub-agent's card: %q", got)
	}
	a.SubSeekDone("w1")
	if got := a.SubSeek("w1"); got != "" {
		t.Errorf("the card seek is once: %q", got)
	}
	// A sub-agent with no parent known is a conversation of its own.
	nui.OpenAgent(a, client.Agent{ID: "s2", Role: client.RoleSubagent}, false)
	if got := a.Router.Path(); got != "/session/s2" {
		t.Errorf("orphan sub-agent opened %q", got)
	}
	// Beside with no columns set falls back to opening in place.
	if nui.OpenBeside == nil {
		nui.OpenAgentID(a, "w9", true)
		if got := a.Router.Path(); got != "/session/w9" {
			t.Errorf("beside without columns opened %q", got)
		}
	}
}
