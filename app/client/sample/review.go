package sample

import (
	"context"
	"errors"
	"fmt"

	"paddock/app/client"
)

func (m *Mock) Review(ctx context.Context, id string, in client.ReviewInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return fmt.Errorf("no session %s", id)
	}
	target := "the uncommitted changes"
	switch in.What {
	case client.ReviewBranch:
		target = "the changes against " + in.Base
	case client.ReviewCommit:
		target = "commit " + in.Commit
	}
	if in.By.Self {
		if a.Program == "codex" { // its own command, as the Hub sends it
			cmd := "/review"
			switch in.What {
			case client.ReviewBranch:
				cmd = "/review-branch " + in.Base
			case client.ReviewCommit:
				cmd = "/review-commit " + in.Commit
			}
			m.addItemLocked(id, client.Item{Kind: "user", Text: cmd})
		} else {
			m.addItemLocked(id, client.Item{Kind: "user", Text: "[Paddock review] review your own changes: " + target})
		}
		m.notify(client.Change{Kind: "session", SessionID: id})
		return nil
	}
	by, prog, model := "Reviewer", in.By.Program, in.By.Model
	if r := m.agentLocked(in.By.Session); r != nil {
		by, prog, model = r.Name, r.Program, r.Model
	} else if in.By.Session != "" {
		return errors.New("no such reviewer")
	}
	r := &client.Review{ID: fmt.Sprintf("rv-%d", len(m.st.sessions[id].Items)+1), Target: target, By: by, Program: prog, Model: model, Verdict: "revise",
		Text: "1. `add.go:3` — Add subtracts: `return a - b` should be `a + b`.\n2. No test covers a negative operand; add one to `add_test.go`."}
	m.addItemLocked(id, client.Item{Kind: "review", Review: r, Text: client.ReviewText(r)})
	m.notify(client.Change{Kind: "session", SessionID: id})
	return nil
}

func (m *Mock) SendBackReview(ctx context.Context, id, rid string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[id]
	if d == nil {
		return fmt.Errorf("no session %s", id)
	}
	for i := range d.Items {
		if r := d.Items[i].Review; r != nil && r.ID == rid {
			r.Sent = true
			m.addItemLocked(id, client.Item{Kind: "user", Text: "[Paddock review] Findings of " + r.By + "'s review of " + r.Target + ":\n\n" + r.Text})
			m.notify(client.Change{Kind: "session", SessionID: id})
			return nil
		}
	}
	return fmt.Errorf("no review %s", rid)
}

// RetryReview finishes the review at once, with the sample's findings.
func (m *Mock) RetryReview(ctx context.Context, id, rid string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[id]
	if d == nil {
		return fmt.Errorf("no session %s", id)
	}
	for i := range d.Items {
		if r := d.Items[i].Review; r != nil && r.ID == rid && r.Error != "" {
			r.Error, r.Verdict = "", "revise"
			r.Text = "1. `add.go:3` — Add subtracts: `return a - b` should be `a + b`."
			d.Items[i].Text = client.ReviewText(r)
			m.notify(client.Change{Kind: "session", SessionID: id})
			return nil
		}
	}
	return fmt.Errorf("no review %s that did not finish", rid)
}

func (m *Mock) SetReviewRule(ctx context.Context, id string, in client.ReviewRuleInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil || in.By.Self {
		return errors.New("choose another agent")
	}
	t := m.taskLocked(a.TaskID)
	if t == nil {
		return errors.New("the agent is in no team")
	}
	r := client.ReviewRule{Of: id, By: in.By.Session, Program: in.By.Program, Model: in.By.Model, Rounds: in.Rounds}
	if r.Rounds <= 0 {
		r.Rounds = client.DefaultReviewRounds
	}
	t.Reviews = append(dropRule(t.Reviews, id), r)
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) DropReviewRule(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a := m.agentLocked(id); a != nil {
		if t := m.taskLocked(a.TaskID); t != nil {
			t.Reviews = dropRule(t.Reviews, id)
		}
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func dropRule(rs []client.ReviewRule, of string) []client.ReviewRule {
	var out []client.ReviewRule
	for _, r := range rs {
		if r.Of != of {
			out = append(out, r)
		}
	}
	return out
}
