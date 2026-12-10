package client

import "testing"

// A deleted (or archived) sub-agent of a team's tree leaves the sidebar
// with what is under it, as a deleted member does; one that finished
// leaves it too (its card in the parent's conversation keeps it).
func TestHiddenSubagentLeavesTheTree(t *testing.T) {
	ts := TeamStatus{ID: "t1", Lead: "s1", Members: []TeamMember{{ID: "s1", Agent: "claude"}}}
	tree := []*TeamNode{{Session: "s1", Kind: "agent", Children: []*TeamNode{
		{Session: "s1:a", Kind: "subagent", Name: "kept", Status: "running"},
		{Session: "s1:d", Kind: "subagent", Name: "finished", Status: "done"},
		{Session: "s1:b", Kind: "subagent", Name: "deleted", Children: []*TeamNode{{Session: "s1:c", Kind: "subagent", Name: "under"}}},
	}}}
	w := &Workspace{}
	(&Live{}).applyTeams(w, teamLayer{teams: []TeamStatus{ts}, trees: map[string][]*TeamNode{"t1": tree},
		hidden: map[string]bool{"s1:b": true}}, nil, nil)
	got := map[string]bool{}
	for _, a := range w.Agents {
		got[a.ID] = true
	}
	if !got["s1:a"] || got["s1:b"] || got["s1:c"] || got["s1:d"] {
		t.Fatalf("agents %v", got)
	}
}
