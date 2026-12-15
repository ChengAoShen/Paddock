package team

import (
	"sync"

	"paddock/internal/agentcfg"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// toolset answers the `paddock` MCP server's question which of the bus
// tools its session is offered (mcpbus.ToolsetCall). The answer is fixed
// for the conversation's whole life (agentd Meta.Bus): adding tools in
// the middle of a conversation changes the tool list at the head of every
// later request and throws away the model's prompt cache.
//
//   - SetTeam (every bus tool) for a conversation that starts in a team: a
//     member of a team of more than one, of a team made to have several (a
//     lead of lead_workers or versions), a worker given its task by
//     another agent, or a team with an advisor; and for a program that
//     shows the model MCP tools by name only (agentcfg LazyTools: Qwen
//     Code about 60 tokens a request, OpenCode about 110).
//   - SetSolo for one that starts on its own: the tools that need no
//     teammate, delegate and send_message, and one small tool, team, that
//     runs the other team tools by name once it has a team (its first
//     delegate makes one). The full team set would cost each request of
//     every lone agent about 4.2 KB more (mcpbus TestToolBudget).
//
// A conversation that joins a team later keeps SetSolo and works through
// team; no program is started again for new tools.
func (h *Hub) toolset(id string) mcpbus.Result {
	// spawn names a new session's team after the agent has started: wait
	// for it, so the first tools/list sees the team.
	h.hold.Lock()
	h.hold.Unlock() //nolint:staticcheck // a barrier, not a critical section
	if set, ok := busSet.Load(busKey{h, id}); ok {
		return mcpbus.Text(set.(string))
	}
	if meta, err := h.m.Session(id); err == nil && (meta.Bus == mcpbus.SetSolo || meta.Bus == mcpbus.SetTeam) {
		busSet.Store(busKey{h, id}, meta.Bus)
		return mcpbus.Text(meta.Bus)
	}
	me := h.EnsureRow(id)
	set := mcpbus.SetSolo
	if a := agentcfg.Find(me.Agent); a != nil && a.LazyTools || h.inTeam(me) {
		set = mcpbus.SetTeam
	}
	busSet.Store(busKey{h, id}, set)
	_ = h.m.SetBus(id, set) // a session agentd does not hold keeps it in memory only
	return mcpbus.Text(set)
}

func (h *Hub) inTeam(me store.Session) bool {
	if me.DelegatedBy != "" && me.DelegatedBy != store.ToHuman {
		return true
	}
	if me.Team == "" {
		return false
	}
	if t, err := h.db.Team(me.Team); err == nil && (t.Template == TemplateLead || t.Template == TemplateVersions || t.Template == TemplateAdvised) {
		return true
	}
	if _, ok := h.AdvisorOf(me.Team); ok {
		return true
	}
	members, _ := h.Members(me.Team)
	return len(members) > 1
}

type busKey struct {
	h  *Hub
	id string
}

// busSet holds each session's tool set once its server has asked (the
// same as agentd Meta.Bus, also for a session agentd does not hold).
var busSet sync.Map
