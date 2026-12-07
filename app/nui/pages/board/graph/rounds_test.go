package graph

import (
	"testing"

	"paddock/app/client"
)

// A loop past three rounds folds its earlier finished rounds into a chip;
// its later rounds still show.
func TestLayoutLoopRounds(t *testing.T) {
	w := mockWorkspace(t, "")
	var last *client.Agent
	for i := range w.Agents {
		if a := &w.Agents[i]; a.Iteration > 0 && (last == nil || a.Iteration > last.Iteration) {
			last = a
		}
	}
	if last == nil {
		t.Skip("no loop in the sample")
	}
	for _, a := range w.Agents {
		if a.TaskID == last.TaskID {
			t.Logf("%s it=%d parent=%s role=%s status=%s", a.ID, a.Iteration, a.ParentID, a.Role, a.Status)
		}
	}
	for _, tk := range w.Tasks {
		if tk.ID == last.TaskID {
			t.Logf("task lead %s", tk.Lead)
		}
	}
	for n := 1; n <= 3; n++ {
		prev := *last
		for i := range w.Agents {
			if w.Agents[i].ID == last.ID {
				w.Agents[i].Status = client.StatusDone
			}
		}
		nx := prev
		nx.ID = prev.ID + "-next"
		nx.Iteration = prev.Iteration + 1
		nx.ParentID = prev.ID
		nx.Status = client.StatusRunning
		w.Agents = append(w.Agents, nx)
		last = &w.Agents[len(w.Agents)-1]
		pr := defaultPrefs()
		pr.Fold = map[string]bool{"g:t:" + last.TaskID: true}
		L := Compute(InputFrom(w, pr, nil, nil, nil, 840, 700), nil)
		shown := 0
		for _, a := range w.Agents {
			if a.TaskID == last.TaskID && a.Iteration > 0 && L.ByID[a.ID] != nil {
				shown++
			}
		}
		if L.ByID[last.ID] == nil || shown < 2 {
			ids := []string{}
			for _, nd := range L.Nodes {
				if nd.Group == "p:research" || true {
					ids = append(ids, nd.ID)
				}
			}
			t.Errorf("%d rounds more: %d rounds shown, last %v; nodes %v", n, shown, L.ByID[last.ID] != nil, ids)
		}
	}
}
