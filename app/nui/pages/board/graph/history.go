package graph

import (
	"sort"

	"paddock/app/client"
)

// Hand-off history is no agent of its own on the graph: a session handed
// off (RoleHistory, or HandedTo set) belongs to the place of the session
// that took its work over, which shows how many it holds and lists them
// in its panel.

// IsHistory reports whether a is hand-off history.
func IsHistory(a client.Agent) bool { return a.Role == client.RoleHistory || a.HandedTo != "" }

// Folded takes hand-off history out of agents: kept are the others (a
// teammate under a session handed off moves under the one holding its
// place now), hist the history of each place, newest first. History whose
// place is not among agents stays, as an agent of its own.
func Folded(agents []client.Agent) (kept []client.Agent, hist map[string][]client.Agent) {
	byID := make(map[string]*client.Agent, len(agents))
	for i := range agents {
		byID[agents[i].ID] = &agents[i]
	}
	// place is the session holding a's place now, "" when none is shown.
	place := func(a *client.Agent) string {
		for range 32 {
			if !IsHistory(*a) {
				return a.ID
			}
			next := a.HandedTo
			if next == "" {
				next = a.ParentID // the Hub's history sits under its successor
			}
			b := byID[next]
			if b == nil || b == a {
				return ""
			}
			a = b
		}
		return ""
	}
	at := map[string]string{}
	for i := range agents {
		if IsHistory(agents[i]) {
			if p := place(&agents[i]); p != "" {
				at[agents[i].ID] = p
			}
		}
	}
	if len(at) == 0 {
		return agents, nil
	}
	hist = map[string][]client.Agent{}
	kept = make([]client.Agent, 0, len(agents)-len(at))
	for _, a := range agents {
		if p, ok := at[a.ID]; ok {
			hist[p] = append(hist[p], a)
			continue
		}
		if p, ok := at[a.ParentID]; ok {
			a.ParentID = p
		}
		kept = append(kept, a)
	}
	for _, h := range hist {
		sort.SliceStable(h, func(i, j int) bool { return h[i].Started.After(h[j].Started) })
	}
	return kept, hist
}
