package team

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// request_mode for the mode the session is already in asks nobody and
// tells the agent to go ahead (Codex in Paddock's edit mode sees a
// read-only sandbox of its own and asks for edit mode).
func TestRequestModeAlreadyInIt(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	script := acptest.Script(acptest.Step{Tool: "request_mode", Args: args(map[string]any{"mode": "edit", "reason": "write haiku.md"})})
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Edit", Description: script, Dir: repo, Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &ts)
	e.idle(t, ts.Lead, 1)
	var text strings.Builder
	for _, ev := range e.h.ReadLog(ts.Lead) {
		var n acp.SessionNotification
		if ev.Kind == agentd.EventUpdate && json.Unmarshal(ev.Data, &n) == nil && n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil {
			text.WriteString(n.Update.Content.Text)
		}
	}
	if !strings.Contains(text.String(), "request_mode: You are already in edit mode: go ahead. Paddock approves your edits") {
		t.Fatalf("agent saw: %s", text.String())
	}
	for _, x := range e.m.Approvals() {
		if x.Type == agentd.ApprovalMode {
			t.Fatalf("a mode item was queued: %+v", x)
		}
	}
}

// request_mode on the `paddock` MCP bus: a mode item in the queue with
// the team's grouping fields; approved, the session switches; report
// done ends the grant. Rules live in the Hub's store.
func TestRequestModeTool(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	script := acptest.Script(
		acptest.Step{Tool: "request_mode", Args: args(map[string]any{"mode": "bypass", "reason": "long test run", "duration": 30})},
		acptest.Step{Perm: &acptest.Perm{Title: "make test", Kind: "execute", Tool: "Bash", Input: args(map[string]string{"command": "make test"})}},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "tests pass"})},
	)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Tests", Description: script, Dir: repo, Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake"}}, &ts)
	id := ts.Lead
	var a agentd.Approval
	waitFor(t, "mode request", 20e9, func() bool {
		for _, x := range e.m.Approvals() {
			if x.Type == agentd.ApprovalMode {
				a = x
				return true
			}
		}
		return false
	})
	if a.Session != id || a.Mode.Mode != "bypass" || a.Mode.Reason != "long test run" || a.Mode.Duration != "30m" || a.Team != ts.ID || a.Task == "" || a.TaskTitle != "Tests" || a.Project == "" {
		t.Fatalf("mode item %+v %+v", a, a.Mode)
	}
	e.post(t, "/v1/approvals/"+a.ID, agentd.AnswerRequest{Decision: "allow"}, nil)
	e.idle(t, id, 1)
	var text strings.Builder
	sawBypass := false
	for _, ev := range e.h.ReadLog(id) {
		switch ev.Kind {
		case agentd.EventUpdate:
			var n acp.SessionNotification
			_ = json.Unmarshal(ev.Data, &n)
			if n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil {
				text.WriteString(n.Update.Content.Text)
			}
		case agentd.EventResolved:
			if strings.Contains(string(ev.Data), `"by":"bypass"`) {
				sawBypass = true
			}
		}
	}
	if !strings.Contains(text.String(), "request_mode: Approved: the session is now in bypass mode until") || !sawBypass || !strings.Contains(text.String(), "perm: yes") {
		t.Fatalf("agent saw: %s (bypass auto: %v)", text.String(), sawBypass)
	}
	// report done ended the grant.
	waitFor(t, "grant ended", 10e9, func() bool {
		meta, _ := e.m.Session(id)
		return meta.PermissionMode == agentd.ModeAsk && meta.ModeGrant == nil
	})

	// Rules over the API, matched for this team's project.
	var rule store.ApprovalRule
	e.post(t, "/v1/rules", store.ApprovalRule{Tool: "Bash", Command: "make *", Project: a.Project}, &rule)
	var rules []store.ApprovalRule
	e.get(t, "/v1/rules", &rules)
	if len(rules) != 1 || rules[0].ID != rule.ID {
		t.Fatalf("rules %+v", rules)
	}
	if err := e.m.Prompt(ctx, id, agentd.PromptRequest{Text: acptest.Script(acptest.Step{Perm: &acptest.Perm{Title: "make lint", Kind: "execute", Tool: "Bash", Input: args(map[string]string{"command": "make lint"})}})}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, id, 2)
	got, _ := e.h.db.ApprovalRule(rule.ID)
	if got.Hits != 1 {
		t.Errorf("rule hits %d", got.Hits)
	}
}

// A fork to another program starts in the source's permission mode, not
// in the source program's own mode id (Codex's ask mode is "read-only",
// which Claude would take for plan); to the same program, in its mode id.
func TestForkMode(t *testing.T) {
	codex := agentd.Meta{Agent: "codex", Mode: "read-only", PermissionMode: agentd.ModeEdit}
	for _, c := range []struct {
		asked, agent string
		want         string
	}{
		{"", "claude", agentd.ModeEdit},
		{"", "codex", "read-only"},
		{"bypass", "claude", "bypass"},
	} {
		if got := forkMode(c.asked, c.agent, codex); got != c.want {
			t.Errorf("fork of codex to %s asking %q: %q, want %q", c.agent, c.asked, got, c.want)
		}
	}
}
