package graph

import (
	"paddock/app/nui"
	"slices"
	"testing"

	"paddock/app/client"
)

func subFoldWorkspace() *client.Workspace {
	return &client.Workspace{
		Projects: []client.Project{{ID: "p"}},
		Tasks:    []client.Task{{ID: "t", ProjectID: "p"}},
		Agents: []client.Agent{
			{ID: "lead", TaskID: "t", Role: client.RoleLead, Status: client.StatusRunning},
			{ID: "run", TaskID: "t", ParentID: "lead", Role: client.RoleSubagent, Status: client.StatusRunning},
		},
		EndedSubs: []client.Agent{
			{ID: "done", TaskID: "t", ParentID: "lead", Role: client.RoleSubagent, Status: client.StatusDone, Ended: true},
			{ID: "failed", TaskID: "t", ParentID: "lead", Role: client.RoleSubagent, Status: client.StatusError, Ended: true},
			{ID: "stopped", TaskID: "t", ParentID: "lead", Role: client.RoleSubagent, Status: client.StatusStopped, Ended: true},
		},
	}
}

func subFoldIDs(l *Layout) []string {
	var ids []string
	for _, n := range l.Nodes {
		ids = append(ids, n.ID)
	}
	slices.Sort(ids)
	return ids
}

// A running sub-agent is a node; the ended ones, however they ended, fold
// into one chip under their parent.
func TestEndedSubagentsFoldByDefault(t *testing.T) {
	L := Compute(InputFrom(subFoldWorkspace(), defaultPrefs(), nil, nil, nil, 1200, 800), nil)
	if L.ByID["run"] == nil {
		t.Fatalf("the running sub-agent is not shown: %v", subFoldIDs(L))
	}
	for _, id := range []string{"done", "failed", "stopped"} {
		if L.ByID[id] != nil {
			t.Errorf("ended sub-agent %q is shown", id)
		}
	}
	chip := L.ByID["chip:lead"]
	if chip == nil || chip.Hidden != 3 || !chip.Finished {
		t.Fatalf("chip = %+v, want 3 finished", chip)
	}
}

// The fold is the person's: a refresh (the same snapshot again, or one
// where another sub-agent ended) neither opens a folded parent nor folds
// an opened one.
func TestSubagentFoldSurvivesRefresh(t *testing.T) {
	pr := defaultPrefs()
	first := subFoldIDs(Compute(InputFrom(subFoldWorkspace(), pr, nil, nil, nil, 1200, 800), nil))
	again := subFoldIDs(Compute(InputFrom(subFoldWorkspace(), pr, nil, nil, nil, 1200, 800), nil))
	if !slices.Equal(first, again) {
		t.Fatalf("the same snapshot twice:\n%v\n%v", first, again)
	}

	// the running one ends: it joins the chip, nothing else comes out
	w := subFoldWorkspace()
	sub := w.Agents[1]
	sub.Status, sub.Ended = client.StatusDone, true
	w.Agents = w.Agents[:1]
	w.EndedSubs = append(w.EndedSubs, sub)
	L := Compute(InputFrom(w, pr, nil, nil, nil, 1200, 800), nil)
	if chip := L.ByID["chip:lead"]; chip == nil || chip.Hidden != 4 || L.ByID["run"] != nil {
		t.Fatalf("after the last one ended: %v", subFoldIDs(L))
	}

	// opened by hand: stays open over refreshes
	pr.Fold = map[string]bool{"a:lead": true}
	for i := 0; i < 2; i++ {
		L := Compute(InputFrom(subFoldWorkspace(), pr, nil, nil, nil, 1200, 800), nil)
		for _, id := range []string{"run", "done", "failed", "stopped"} {
			if L.ByID[id] == nil {
				t.Fatalf("refresh %d: opened by hand, %q is folded", i, id)
			}
		}
	}
	// folded by hand: stays folded, the running one too
	pr.Fold = map[string]bool{"a:lead": false}
	for i := 0; i < 2; i++ {
		L := Compute(InputFrom(subFoldWorkspace(), pr, nil, nil, nil, 1200, 800), nil)
		if chip := L.ByID["chip:lead"]; chip == nil || chip.Hidden != 4 {
			t.Fatalf("refresh %d: folded by hand: %v", i, subFoldIDs(L))
		}
	}
}

// Finding a folded sub-agent (search, focus) shows it for now: its
// parent's fold stays the person's, nothing is saved.
func TestRevealSubagentKeepsFold(t *testing.T) {
	w := subFoldWorkspace()
	w.Agents[1].Status = client.StatusDone // folded into the chip by default
	a := &nui.App{}
	SetPrefs(a, func(p *Prefs) { delete(p.Fold, "a:lead") })
	s := newState()
	g := &gview{ws: func() *client.Workspace { return w }, s: s, p: &nui.Page{App: a}}
	g.reveal(hitRef{id: "run"})
	if _, ok := CurrentPrefs(a).Fold["a:lead"]; ok {
		t.Fatalf("revealing a sub-agent saved its parent's fold: %v", CurrentPrefs(a).Fold)
	}
	if s.peek.Peek() != "run" || s.selected.Peek() != "run" {
		t.Fatalf("peek = %q, selected = %q", s.peek.Peek(), s.selected.Peek())
	}
	pr := defaultPrefs()
	inp := InputFrom(w, pr, nil, nil, nil, 1200, 800)
	if L := Compute(inp, nil); L.ByID["run"] != nil {
		t.Fatalf("folded sub-agent shown without a peek")
	}
	inp.Peek = map[string]bool{"run": true}
	if L := Compute(inp, nil); L.ByID["run"] == nil {
		t.Fatalf("the peeked sub-agent is not shown: %v", subFoldIDs(L))
	}
	if len(pr.Fold) != 0 {
		t.Fatalf("prefs changed: %v", pr.Fold)
	}
}

// The graph's cards list what an agent presented, not every file recorded.
func TestDeliverablesOfPresentedOnly(t *testing.T) {
	w := &client.Workspace{Deliverables: []client.Deliverable{
		{ID: "a", SessionID: "x", Presented: true},
		{ID: "b", SessionID: "x"},
		{ID: "c", SessionID: "x", Presented: true, Hidden: true},
	}}
	g := &gview{ws: func() *client.Workspace { return w }}
	if ds := g.deliverablesOf("x"); len(ds) != 1 || ds[0].ID != "a" {
		t.Fatalf("deliverablesOf = %+v", ds)
	}
}
