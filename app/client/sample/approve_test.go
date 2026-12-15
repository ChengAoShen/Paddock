package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

func pending(m *Mock) map[string]client.Approval {
	w, _ := m.Workspace(context.Background())
	out := map[string]client.Approval{}
	for _, a := range w.Approvals {
		out[a.ID] = a
	}
	return out
}

func TestCommandPattern(t *testing.T) {
	for in, want := range map[string]string{
		"go test ./internal/auth/...": "go test *",
		"npm install @x/y@1":          "npm install *",
		"ls src/routes":               "ls *",
		"make":                        "make",
		"rg -n x":                     "rg *",
	} {
		if got := CommandPattern(in); got != want {
			t.Errorf("CommandPattern(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAlwaysAllowScopeAnswersMatching(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	// "Always allow this tool" for Bash in the Frontend session's agent
	// answers the other read-only Bash call of the same program too.
	if err := m.AnswerWith(ctx, client.AnswerInput{ID: "ap-4", Decision: "allow_always", Scope: "tool"}); err != nil {
		t.Fatal(err)
	}
	p := pending(m)
	if _, ok := p["ap-4"]; ok {
		t.Fatal("ap-4 still pending")
	}
	if _, ok := p["ap-1"]; ok {
		t.Error("ap-1 (same agent, Bash) should have been answered by the new rule")
	}
	if _, ok := p["ap-6"]; !ok {
		t.Error("a dangerous operation must always ask")
	}
	rules, _ := m.ApprovalRules(ctx)
	if len(rules) != 6 {
		t.Errorf("rules = %d, want 6", len(rules))
	}
}

func TestBatchAndModeRequest(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	if err := m.AnswerBatch(ctx, []string{"ap-2", "ap-5"}, "reject_once"); err != nil {
		t.Fatal(err)
	}
	if p := pending(m); len(p) != 6 {
		t.Errorf("pending = %d, want 6", len(p))
	}
	if err := m.AnswerWith(ctx, client.AnswerInput{ID: "ap-7", Decision: "allow_once"}); err != nil {
		t.Fatal(err)
	}
	a := m.agentLocked("a-pv-claude")
	if a.Mode != "bypass" || a.ModeUntil.IsZero() {
		t.Errorf("mode = %q until %v, want a time-boxed bypass", a.Mode, a.ModeUntil)
	}
	if err := m.SetMode(ctx, "a-pv-claude", "ask", 0); err != nil || a.Mode != "ask" {
		t.Errorf("revoke: %v, mode %q", err, a.Mode)
	}
	if err := m.SetMode(ctx, "a-pv-claude", "yolo", 0); err == nil {
		t.Error("unknown mode accepted")
	}
}

func TestQuestionAnswered(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	if err := m.AnswerWith(ctx, client.AnswerInput{ID: "ap-8", Answers: map[string][]string{"q1": {"Both"}, "q2": {"Safari", "Chrome"}}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := pending(m)["ap-8"]; ok {
		t.Fatal("question still pending")
	}
	d, _ := m.Session(ctx, "a-frontend")
	last := d.Items[len(d.Items)-1]
	if last.Kind != "user" || last.Text == "" {
		t.Errorf("answers not in the conversation: %+v", last)
	}
}
