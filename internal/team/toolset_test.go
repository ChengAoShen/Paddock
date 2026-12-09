package team

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// A conversation on its own gets the solo tools, a team made to have
// several (lead_workers) the team's, and a lone agent the team's once a
// teammate joins.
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
	// A teammate joins: the lead's set is the team's.
	lead, _ := e.h.db.Session(ts.Lead)
	if _, err := e.h.db.UpdateSession(meta.ID, func(x *store.Session) { x.Team = lead.Team }); err != nil {
		t.Fatal(err)
	}
	if got := set(ts.Lead); got != mcpbus.SetTeam {
		t.Errorf("with a teammate: %q", got)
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
	for _, ev := range e.h.readLog(id) {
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

// A program that keeps the tools it was first given (the fake, like
// Codex) is started again on its conversation once it is
// idle after joining a team, and then lists the team's tools.
func TestRejoinForTeamTools(t *testing.T) {
	defer func(p time.Duration) { rejoinPoll = p }(rejoinPoll)
	rejoinPoll = 20 * time.Millisecond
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
	ts, err := e.h.CreateTeam(ctx, CreateTeamRequest{Dir: t.TempDir(), Lead: MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 0)
	if err := e.m.Prompt(ctx, ts.Lead, agentd.PromptRequest{Text: acptest.Script(acptest.Step{Tools: "paddock"})}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 1)
	if s := saidBy(e, ts.Lead); !strings.Contains(s, "tools: ") || strings.Contains(s, "list_teammates") {
		t.Fatalf("alone, the agent listed %q", s)
	}
	if got := set(ts.Lead); got != mcpbus.SetSolo {
		t.Fatalf("alone: %q", got)
	}
	// A teammate joins: the next answer is the team's, and the lead is
	// started again for it.
	other, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake2", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, other.ID, 0)
	lead, _ := e.h.db.Session(ts.Lead)
	if _, err := e.h.db.UpdateSession(other.ID, func(x *store.Session) { x.Team = lead.Team }); err != nil {
		t.Fatal(err)
	}
	if got := set(ts.Lead); got != mcpbus.SetTeam {
		t.Fatalf("with a teammate: %q", got)
	}
	waitFor(t, "the note that the team's tools are connected", 30*time.Second, func() bool {
		for _, ev := range e.h.readLog(ts.Lead) {
			if ev.Kind == agentd.EventNotice && strings.Contains(string(ev.Data), TeamToolsNote) {
				return true
			}
		}
		return false
	})
	e.idle(t, ts.Lead, 1)
	readies := 0
	for _, ev := range e.h.readLog(ts.Lead) {
		if ev.Kind == agentd.EventReady {
			readies++
		}
	}
	if readies != 2 {
		t.Errorf("started %d times, want 2", readies)
	}
	if err := e.m.Prompt(ctx, ts.Lead, agentd.PromptRequest{Text: acptest.Script(acptest.Step{Tools: "paddock"})}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 2)
	if s := saidBy(e, ts.Lead); strings.Count(s, "list_teammates") != 1 {
		t.Errorf("after joining, the agent listed %q", s)
	}
}

// The programs the Hub knows by their facts (agentcfg): Qwen Code has
// the team's set from the start; Claude Code, which asks again when told,
// is not started again.
func TestToolsetByProgram(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	add := func(program string) string {
		x := store.Session{ID: "s-" + program, Kind: store.KindAgent, Agent: program, Status: agentd.StatusIdle}
		if err := e.h.db.PutSession(x); err != nil {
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
	if got := set(c); got != mcpbus.SetTeam {
		t.Errorf("claude delegated to: %q", got)
	}
	if _, busy := rejoining.Load(busKey{e.h, c}); busy {
		t.Error("claude is started again; it asks for the tools itself")
	}
}
