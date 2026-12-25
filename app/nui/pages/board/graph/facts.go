package graph

import (
	"paddock/app/client"
	"paddock/app/nui"
)

// facts are what the graph derives from a workspace once, for every card.
type facts struct {
	machines  machinesT
	approvals map[string]int
	hist      map[string][]client.Agent // each place's hand-off history (history.go)
	subCount  map[string]int
	lastMsg   map[string]client.TeamMessage
	attn      map[string][]client.AttentionItem
	drafts    []client.Agent // the drafts as cards (client.DraftAgents)
}

func factsOf(w *client.Workspace) *facts {
	f := &facts{machines: machinesOf(w), approvals: ApprovalsOf(w), subCount: map[string]int{}, lastMsg: map[string]client.TeamMessage{},
		attn: map[string][]client.AttentionItem{}, drafts: client.DraftAgents(w)}
	_, f.hist = Folded(w.Agents)
	for _, a := range w.Agents {
		if a.Role == client.RoleSubagent && a.ParentID != "" {
			f.subCount[a.ParentID]++
		}
	}
	for _, m := range w.Messages {
		if x, ok := f.lastMsg[m.To]; !ok || x.Time.Before(m.Time) {
			f.lastMsg[m.To] = m
		}
	}
	for _, m := range w.Messages {
		f.lastMsg[m.From] = m // its own words win
	}
	for _, it := range w.Attention {
		f.attn[it.SessionID] = append(f.attn[it.SessionID], it)
	}
	return f
}

// w is the workspace, followed in a binding; never nil.
func (g *gview) w() *client.Workspace {
	if w := g.ws(); w != nil {
		return w
	}
	return &client.Workspace{}
}

// f are the workspace's facts, followed in a binding.
func (g *gview) f() *facts {
	if g.factsM == nil {
		return factsOf(g.w())
	}
	return g.factsM.Get()
}

// full says whether this device may do everything (a phone or another
// computer may only look, or only approve).
func (g *gview) full() bool { return nui.Can(g.w(), "full") }

// agent is a value of agent (or draft) id for a view of it, which keeps the
// last one while the agent goes.
func (g *gview) agent(id string) func() client.Agent {
	var last client.Agent
	return func() client.Agent {
		if a := g.findAgent(id); a != nil {
			last = *a
		}
		return last
	}
}
