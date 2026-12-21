package secretary

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// A retry wants the transcript read first; its card does nothing
// until confirmed; a confirm after the agent moved on is refused and the
// card says so; a confirmed retry reaches the agent and is the last
// handled item, which the next brief tells.
func TestSecretaryWorkProposals(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{Brief: true}).Session
	ctx := context.Background()

	if r := e.call(t, sec, "propose_work", work("quota ran out", map[string]any{"action": "retry", "session": w.ID})); !r.IsError ||
		!strings.Contains(r.Content[0].Text, "session_summary") {
		t.Fatalf("a retry without reading first: %+v", r)
	}
	e.call(t, sec, "session_summary", map[string]string{"session": w.ID})
	if r := e.call(t, sec, "propose_work", work("quota ran out", map[string]any{"action": "retry", "session": w.ID, "text": "go on with the tests"})); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	st := e.sec.Secretary()
	if len(st.WorkProposals) != 1 || st.WorkProposals[0].Kind != WorkRetry || st.WorkProposals[0].Steps[0].Session != w.ID {
		t.Fatalf("proposals %+v", st.WorkProposals)
	}
	p := st.WorkProposals[0]
	if msgs, _ := e.h.Store().Inbox(w.ID, false); len(msgs) != 0 {
		t.Fatal("a proposal did something before the confirm")
	}

	// The agent moves on: the confirm is refused, the card stays, stale.
	e.h.Store().UpdateSession(w.ID, func(x *store.Session) { x.ReportStatus, x.ReportSummary = "failed", "again" })
	if _, err := e.sec.DecideWorkProposal(ctx, p.ID, true); err == nil {
		t.Fatal("a stale proposal went through")
	}
	if st := e.sec.Secretary(); len(st.WorkProposals) != 1 || !st.WorkProposals[0].Stale {
		t.Fatalf("the stale card: %+v", st.WorkProposals)
	}
	e.sec.DecideWorkProposal(ctx, p.ID, false)

	// Proposed again and confirmed: the agent gets the words.
	e.call(t, sec, "session_summary", map[string]string{"session": w.ID})
	e.call(t, sec, "propose_work", work("quota is back", map[string]any{"action": "retry", "session": w.ID, "text": "go on with the tests"}))
	p = e.sec.Secretary().WorkProposals[0]
	var got SecretaryState
	e.post(t, "/v1/secretary/work-proposals/"+p.ID, map[string]bool{"accept": true}, &got)
	if len(got.WorkProposals) != 0 || got.LastHandled == nil || !strings.Contains(got.LastHandled.Outcome, "done: retry") {
		t.Fatalf("after the confirm: %+v %+v", got.WorkProposals, got.LastHandled)
	}
	msgs, _ := e.h.Store().Inbox(w.ID, false)
	if len(msgs) != 1 || msgs[0].From != store.ToHuman || msgs[0].Text != "go on with the tests" {
		t.Fatalf("the retry's message: %+v", msgs)
	}
	if line := e.sec.lastHandledLine(); !strings.Contains(line, "retry") || !strings.Contains(line, "is now") {
		t.Fatalf("last handled: %q", line)
	}
	text := e.sec.briefText([]briefItem{{key: "k", line: "something", group: "project web · team T"}})
	if !strings.Contains(text, "project web · team T:\n- something") || !strings.Contains(text, "Last handled") || !strings.Contains(text, briefParts) {
		t.Fatalf("brief: %s", text)
	}
}

// A batch takes ordinary approvals only; a review step checks what it
// looks at; one step of any kind is a proposal too, ten at most.
func TestSecretaryBatch(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	if err := e.m.Prompt(context.Background(), w.ID, agentd.PromptRequest{Text: "wait"}); err != nil {
		t.Fatal(err)
	}
	ap := e.pending(t, w.ID)
	if r := e.call(t, sec, "propose_work", map[string]any{"reason": "x", "steps": []map[string]any{}}); !r.IsError {
		t.Fatal("a proposal of nothing")
	}
	eleven := []map[string]any{}
	for range 11 {
		eleven = append(eleven, map[string]any{"action": "stop", "session": w.ID})
	}
	if r := e.call(t, sec, "propose_work", map[string]any{"reason": "x", "steps": eleven}); !r.IsError {
		t.Fatal("eleven steps")
	}
	if r := e.call(t, sec, "propose_work", map[string]any{"reason": "x", "steps": []map[string]any{
		{"action": "review", "session": w.ID, "what": "everything"}, {"action": "stop", "session": w.ID}}}); !r.IsError {
		t.Fatal("a review of nothing it knows")
	}
	if r := e.call(t, sec, "propose_work", work("x", map[string]any{"action": "stop", "session": w.ID})); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	if p := e.sec.Secretary().WorkProposals[0]; p.Kind != WorkBatch || len(p.Steps) != 1 {
		t.Fatalf("a stop alone: %+v", p)
	}
	e.sec.DecideWorkProposal(context.Background(), e.sec.Secretary().WorkProposals[0].ID, false)
	r := e.call(t, sec, "propose_work", map[string]any{"reason": "routine", "title": "unblock", "steps": []map[string]any{
		{"action": "approval", "approval_ids": []string{ap.ID}, "decision": "allow"},
		{"action": "message", "session": w.ID, "text": "carry on"}}})
	if r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	p := e.sec.Secretary().WorkProposals[0]
	if _, err := e.sec.DecideWorkProposal(context.Background(), p.ID, true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approval answered", 10*time.Second, func() bool {
		for _, a := range e.m.Approvals() {
			if a.ID == ap.ID {
				return false
			}
		}
		return true
	})
	// A dangerous approval or a mode request never goes in a proposal.
	if err := proposableApproval(agentd.Approval{ID: "x", Type: agentd.ApprovalPermission, Danger: []agentd.GuardHit{{Message: "rm -rf"}}}); err == nil {
		t.Fatal("a dangerous approval was proposable")
	}
	if err := proposableApproval(agentd.Approval{ID: "x", Type: agentd.ApprovalMode}); err == nil {
		t.Fatal("a mode request was proposable")
	}
}

// There is no triage or snooze after 0.0.23: the tools are gone, and
// 0.0.23's marks stay stored, unread and untouched (a downgrade has them).
func TestSecretaryNoTriage(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	if err := e.m.Prompt(context.Background(), w.ID, agentd.PromptRequest{Text: "wait"}); err != nil {
		t.Fatal(err)
	}
	ap := e.pending(t, w.ID)
	old := `{"approval:` + ap.ID + `":{"item":"approval:` + ap.ID + `","level":"now","note":"blocks the build","snoozed_until":"2999-01-01T00:00:00Z","at":"2026-12-01T00:00:00Z"}}`
	if err := e.h.Store().PutKV("secretary/marks", old); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"triage", "snooze"} {
		if r := e.call(t, sec, tool, map[string]any{"item": "approval:" + ap.ID, "level": "now", "minutes": 30}); !r.IsError {
			t.Fatalf("%s still runs", tool)
		}
	}
	// The approval stays in the brief, with its hint; the old marks are
	// as they were.
	found := false
	for _, it := range e.sec.attention(sec) {
		found = found || strings.HasPrefix(it.key, "a:") && strings.Contains(it.line, "→")
	}
	if !found {
		t.Fatal("no hint on the approval's line")
	}
	var st map[string]any
	e.get(t, "/v1/secretary", &st)
	if _, ok := st["marks"]; ok {
		t.Fatal("the state still has marks")
	}
	if v, _ := e.h.Store().GetKV("secretary/marks"); v != old {
		t.Fatalf("the old marks changed: %s", v)
	}
}

// one is propose_work's arguments for one step of action: reason and goal
// go on the proposal, the rest on the step.
func one(action string, a map[string]any) map[string]any {
	st := map[string]any{"action": action}
	out := map[string]any{"steps": []map[string]any{st}}
	for k, v := range a {
		if k == "reason" || k == "goal" {
			out[k] = v
		} else {
			st[k] = v
		}
	}
	return out
}

// work is propose_work's arguments for steps.
func work(reason string, steps ...map[string]any) map[string]any {
	return map[string]any{"reason": reason, "steps": steps}
}

// propose_rule: the same rule again is one card; past the cap the oldest
// goes, and a confirm makes the rule.
func TestSecretaryRuleProposalsNeverDeadEnd(t *testing.T) {
	e := newEnv(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	for range 2 {
		e.call(t, sec, "propose_rule", map[string]string{"decision": "allow", "pattern": "go test *", "reason": "routine"})
	}
	if n := len(e.sec.Secretary().Proposals); n != 1 {
		t.Fatalf("the same rule twice: %d cards", n)
	}
	for i := range proposalCap {
		r := e.call(t, sec, "propose_rule", map[string]string{"decision": "allow", "pattern": "make t" + string(rune('a'+i)), "reason": "routine"})
		if r.IsError {
			t.Fatalf("proposal %d: %s", i, r.Content[0].Text)
		}
	}
	st := e.sec.Secretary()
	if len(st.Proposals) != proposalCap || st.Proposals[0].Pattern == "go test *" {
		t.Fatalf("past the cap: %d, first %q", len(st.Proposals), st.Proposals[0].Pattern)
	}
	var got SecretaryState
	e.post(t, "/v1/secretary/proposals/"+st.Proposals[0].ID, map[string]bool{"accept": true}, &got)
	if len(got.Proposals) != proposalCap-1 || got.LastHandled == nil || !strings.Contains(got.LastHandled.Outcome, "rule now") {
		t.Fatalf("after the confirm: %d, %+v", len(got.Proposals), got.LastHandled)
	}
}
