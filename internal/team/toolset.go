package team

import (
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentd"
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
//
// A server that answered solo asks again every 10 s, and when the answer
// becomes team it tells its program the tools changed. A program that
// keeps the list it was first given (agentcfg ToolsChanged false) is
// given the team's tools another way: from the start when they cost it
// next to nothing (LazyTools: Qwen Code about 60 tokens a request,
// OpenCode about 110), else by starting it again on its conversation once
// it is idle (rejoin). Kimi Code keeps its first tools even then
// (SettledTools): a lone Kimi that joins a team has the team's tools in
// its next conversation only.
func (h *Hub) toolset(id string) mcpbus.Result {
	// spawn names a new session's team after the agent has started: wait
	// for it, so the first tools/list sees the team.
	h.hold.Lock()
	h.hold.Unlock() //nolint:staticcheck // a barrier, not a critical section
	me := h.ensureRow(id)
	a := agentcfg.Find(me.Agent)
	if a != nil && a.LazyTools || h.inTeam(me) {
		if _, was := soloBus.LoadAndDelete(busKey{h, id}); was && (a == nil || !a.ToolsChanged && !a.LazyTools && !a.SettledTools) {
			h.rejoin(id)
		}
		return mcpbus.Text(mcpbus.SetTeam)
	}
	soloBus.Store(busKey{h, id}, true)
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

type busKey struct {
	h  *Hub
	id string
}

// soloBus holds the sessions whose `paddock` server was last told solo;
// rejoining the sessions being started again for the team's tools.
var soloBus, rejoining sync.Map

// rejoinPoll is how often a session waiting to be given the team's tools
// is looked at; rejoinWait how long it may stay busy before Paddock gives
// up (its next start gives it the tools anyway).
var (
	rejoinPoll = 2 * time.Second
	rejoinWait = 12 * time.Hour
)

// TeamToolsNote is the line the conversation shows when its program was
// started again to be given the team's tools.
const TeamToolsNote = "Team tools connected"

// rejoin gives a session whose program does not take tools added later
// the team's tools: once it is idle (no turn, approval or queued prompt),
// its program starts again on its conversation (session/load, so it keeps
// its context) and its `paddock` server then offers the team's set. Only
// for a program that reloads its conversation; any other gets the tools
// at its next start, as before.
func (h *Hub) rejoin(id string) {
	h.mu.Lock()
	canLoad := h.caps[id]
	h.mu.Unlock()
	if !canLoad {
		return
	}
	key := busKey{h, id}
	if _, busy := rejoining.LoadOrStore(key, true); busy {
		return
	}
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		defer rejoining.Delete(key)
		deadline := time.Now().Add(rejoinWait)
		for time.Now().Before(deadline) {
			select {
			case <-h.ctx.Done():
				return
			case <-time.After(rejoinPoll):
			}
			meta, err := h.m.Session(id)
			if err != nil || meta.Status == agentd.StatusStopped || meta.Status == agentd.StatusExited || meta.Status == agentd.StatusError {
				return // its next start gives it the team's tools
			}
			if meta.Status != agentd.StatusIdle || len(meta.Queue) > 0 {
				continue
			}
			if err := h.m.StopIdleSession(h.ctx, id); err != nil {
				continue // busy again
			}
			if _, err := h.m.Resume(h.ctx, id); err != nil {
				h.log.Warn("start again for the team's tools", "session", id, "err", err)
				return
			}
			h.m.Publish(id, agentd.EventNotice, map[string]string{"message": TeamToolsNote, "note": "team_tools"})
			return
		}
	}()
}
