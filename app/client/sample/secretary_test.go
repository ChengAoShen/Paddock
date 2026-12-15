package sample

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

// The sample's secretary is off unless asked for; on, it has its canned
// exchange, a suggestion on an approval and a proposal, and it answers.
func TestMockSecretary(t *testing.T) {
	m := New(false)
	defer m.Close()
	m.SetTurnTime(10 * time.Millisecond)
	ctx := context.Background()
	w, _ := m.Workspace(ctx)
	if w.Secretary == nil || w.Secretary.Enabled || w.Secretary.Session != "" {
		t.Fatalf("off by default: %+v", w.Secretary)
	}
	for _, a := range w.Approvals {
		if a.Suggestion != nil {
			t.Fatal("a suggestion while off")
		}
	}
	if _, err := m.OpenSecretary(ctx); err == nil {
		t.Fatal("opened while off")
	}
	if _, err := m.SaveSecretary(ctx, client.SecretarySettings{Enabled: true, Agent: "claude", Brief: true}); err != nil {
		t.Fatal(err)
	}
	w, _ = m.Workspace(ctx)
	s := w.Secretary
	if !s.Enabled || s.Session != MockSecretaryID || s.Unread != 2 || !strings.Contains(s.Last, "Two agents are blocked") || !strings.Contains(s.NotesPreview, "admins") || len(s.Proposals) != 1 {
		t.Fatalf("on: %+v", s)
	}
	sugg := 0
	for _, a := range w.Approvals {
		if a.Suggestion != nil {
			sugg++
			if !(a.ID == "ap-1" && a.Suggestion.Decision == "allow" || a.ID == "ap-6" && a.Suggestion.Decision == "reject") {
				t.Fatalf("suggestion %+v", a)
			}
		}
	}
	if sugg != 2 {
		t.Fatalf("suggestions %d", sugg)
	}
	d, err := m.Session(ctx, MockSecretaryID)
	if err != nil || d.Agent.Role != client.RoleSecretary || len(d.Items) < 4 {
		t.Fatalf("its conversation %+v %v", d, err)
	}
	if err := m.SecretarySeen(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Prompt(ctx, MockSecretaryID, client.PromptInput{Text: "What's going on?"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		w, _ = m.Workspace(ctx)
		if w.Secretary.Unread == 1 && strings.Contains(w.Secretary.Last, "passkey team is halfway") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no answer: %+v", w.Secretary)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Its proposal waits in the queue and is confirmed there.
	if _, ok := client.ProposalItem(w, client.ProposalRule, "rp-1"); !ok {
		t.Fatalf("not in the queue: %+v", client.ProposalItems(w))
	}
	if err := m.AnswerWith(ctx, client.AnswerInput{ID: "proposal-rule-rp-1", Decision: client.DecisionConfirm}); err != nil {
		t.Fatal(err)
	}
	if w, _ = m.Workspace(ctx); len(client.ProposalItems(w)) != 3 { // a plan, a retry, a team
		t.Fatalf("after the confirm: %+v", client.ProposalItems(w))
	}
	rules, _ := m.ApprovalRules(ctx)
	if rules[len(rules)-1].Pattern != "go test ./..." {
		t.Fatalf("rules %+v", rules)
	}
	if _, err := m.SaveSecretary(ctx, client.SecretarySettings{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if w, _ = m.Workspace(ctx); w.Secretary.Enabled || w.Secretary.Running() {
		t.Fatalf("off: %+v", w.Secretary)
	}
}

// The sample Secretary Bot answers by what is asked: what is blocked, the
// approvals, or what it sees counted from the sample.
func TestMockSecretaryReplies(t *testing.T) {
	m := New(false)
	defer m.Close()
	m.SetTurnTime(5 * time.Millisecond)
	m.SetSecretary(true)
	ctx := context.Background()
	for _, c := range []struct{ ask, want string }{
		{"anything blocked?", "Two agents are blocked"},
		{"which approvals?", "Approvals waiting: "},
		{"hello", "Here is what I see: "},
	} {
		if err := m.Prompt(ctx, MockSecretaryID, client.PromptInput{Text: c.ask}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			w, _ := m.Workspace(ctx)
			if strings.HasPrefix(w.Secretary.Last, c.want) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%q: %q", c.ask, w.Secretary.Last)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}
