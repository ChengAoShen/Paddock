package team

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// A conversation on its own gets the solo tools, a team made to have
// several (lead_workers) the team's; a lone agent keeps the solo tools
// when a teammate joins, also once the Hub forgot what it said (agentd
// Meta.Bus), and a new conversation in the team gets the team's.
func TestToolset(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	set := func(id string) string {
		t.Helper()
		r, err := e.h.Call(ctx, id, mcpbus.ToolsetCall, args(map[string]any{}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Joined()
	}
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	if got := set(meta.ID); got != mcpbus.SetSolo {
		t.Errorf("a conversation alone: %q", got)
	}
	ts, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: t.TempDir(), Lead: MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 0)
	if got := set(ts.Lead); got != mcpbus.SetSolo {
		t.Errorf("a single team's lead: %q", got)
	}
	// A teammate joins: the lead keeps its set.
	lead, _ := e.h.db.Session(ts.Lead)
	if _, err := e.h.db.UpdateSession(meta.ID, func(x *store.Session) { x.Team = lead.Team }); err != nil {
		t.Fatal(err)
	}
	if got := set(ts.Lead); got != mcpbus.SetSolo {
		t.Errorf("with a teammate: %q", got)
	}
	busSet.Delete(busKey{e.h, ts.Lead})
	if m, _ := e.m.Session(ts.Lead); m.Bus != mcpbus.SetSolo {
		t.Errorf("recorded %q", m.Bus)
	}
	if got := set(ts.Lead); got != mcpbus.SetSolo {
		t.Errorf("with a teammate, after the Hub forgot: %q", got)
	}
	// A conversation that starts in the team gets the team's.
	third, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, third.ID, 0)
	e.h.EnsureRow(third.ID)
	if _, err := e.h.db.UpdateSession(third.ID, func(x *store.Session) { x.Team = lead.Team }); err != nil {
		t.Fatal(err)
	}
	if got := set(third.ID); got != mcpbus.SetTeam {
		t.Errorf("new in a team: %q", got)
	}
	lw, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: t.TempDir(), Template: TemplateLead, Description: "PDT:hi", Lead: MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := set(lw.Lead); got != mcpbus.SetTeam {
		t.Errorf("lead_workers lead: %q", got)
	}
}

// saidBy is what the agent of a session has said so far.
func saidBy(e *env, id string) string {
	var b strings.Builder
	for _, ev := range e.h.ReadLog(id) {
		if ev.Kind != agentd.EventUpdate {
			continue
		}
		var n struct {
			Update struct {
				Kind    string `json:"sessionUpdate"`
				Content struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"update"`
		}
		if json.Unmarshal(ev.Data, &n) == nil && n.Update.Kind == "agent_message_chunk" {
			b.WriteString(n.Update.Content.Text)
		}
	}
	return b.String()
}

// A lone agent that joins a team is not started again and keeps the
// tools it listed at the start (with team); team runs the team tools.
func TestJoinKeepsTools(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ts, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: t.TempDir(), Lead: MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 0)
	if err := e.m.Prompt(ctx, ts.Lead, agentd.PromptRequest{Text: acptest.Script(acptest.Step{Tools: "paddock"})}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 1)
	first := saidBy(e, ts.Lead)
	if !strings.Contains(first, "tools: ") || strings.Contains(first, "list_agents") || !strings.Contains(first, ",team") {
		t.Fatalf("alone, the agent listed %q", first)
	}
	other, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake2", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, other.ID, 0)
	lead, _ := e.h.db.Session(ts.Lead)
	if _, err := e.h.db.UpdateSession(other.ID, func(x *store.Session) { x.Team = lead.Team }); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Prompt(ctx, ts.Lead, agentd.PromptRequest{Text: acptest.Script(
		acptest.Step{Tools: "paddock", Relist: true},
		acptest.Step{Tool: "team", Args: json.RawMessage(`{"action":"list_agents"}`)})}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 2)
	s := saidBy(e, ts.Lead)
	if rest := strings.TrimPrefix(s, first); strings.Contains(rest, "list_agents,") || !strings.Contains(rest, ",team") {
		t.Errorf("after joining, the agent listed %q", rest)
	}
	if !strings.Contains(s, "fake2") {
		t.Errorf("team list_agents did not list the teammate: %q", s)
	}
	readies := 0
	for _, ev := range e.h.ReadLog(ts.Lead) {
		if ev.Kind == agentd.EventReady {
			readies++
		}
	}
	if readies != 1 {
		t.Errorf("started %d times, want 1", readies)
	}
}

// The programs the Hub knows by their facts (agentcfg): Qwen Code, which
// lists MCP tools by name only, has the team's set from the start; Claude
// Code keeps the solo set it started with even once delegated to, and a
// new conversation delegated to has the team's.
func TestToolsetByProgram(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	add := func(program string) string {
		x := store.Session{ID: "s-" + program, Kind: store.KindAgent, Agent: program, Status: agentd.StatusIdle}
		if err := putRow(e.h.db, x); err != nil {
			t.Fatal(err)
		}
		e.h.mu.Lock()
		e.h.caps[x.ID] = true
		e.h.mu.Unlock()
		return x.ID
	}
	set := func(id string) string {
		t.Helper()
		r, err := e.h.Call(ctx, id, mcpbus.ToolsetCall, args(map[string]any{}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Joined()
	}
	q, c := add("qwen"), add("claude")
	if got := set(q); got != mcpbus.SetTeam {
		t.Errorf("qwen alone: %q", got)
	}
	if got := set(c); got != mcpbus.SetSolo {
		t.Errorf("claude alone: %q", got)
	}
	if _, err := e.h.db.UpdateSession(c, func(x *store.Session) { x.DelegatedBy = q }); err != nil {
		t.Fatal(err)
	}
	if got := set(c); got != mcpbus.SetSolo {
		t.Errorf("claude delegated to later: %q", got)
	}
	d := add("codex")
	if _, err := e.h.db.UpdateSession(d, func(x *store.Session) { x.DelegatedBy = q }); err != nil {
		t.Fatal(err)
	}
	if got := set(d); got != mcpbus.SetTeam {
		t.Errorf("codex delegated to from the start: %q", got)
	}
}
