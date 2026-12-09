package team

import (
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// toolset answers the `paddock` MCP server's question which of the bus
// tools its session is offered (mcpbus.ToolsetCall): the team's
// (mcpbus.SetTeam) for a member of a team of more than one, of a team
// made to have several (a lead of lead_workers or versions), a worker
// given its task by another agent, or a team with an advisor; the few
// that need no teammate (mcpbus.SetSolo) for an agent on its own. The
// team tools cost each request of Codex, Kimi, Copilot and Goose about
// 1.7-2.0k tokens (AGENT-TOKENS, 2026-12-09).
func (h *Hub) toolset(id string) mcpbus.Result {
	// spawn names a new session's team after the agent has started: wait
	// for it, so the first tools/list sees the team.
	h.hold.Lock()
	h.hold.Unlock() //nolint:staticcheck // a barrier, not a critical section
	me := h.ensureRow(id)
	if h.inTeam(me) {
		return mcpbus.Text(mcpbus.SetTeam)
	}
	return mcpbus.Text(mcpbus.SetSolo)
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
	if _, ok := h.advisorOf(me.Team); ok {
		return true
	}
	members, _ := h.members(me.Team)
	return len(members) > 1
}
