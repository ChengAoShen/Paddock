package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Review (internal/team review.go): one action, "look at these changes".
// WHAT: the uncommitted changes, against a branch, one commit. WHO: the
// agent itself (its program's own review command where it has one),
// another agent of the team, or a new reviewer of a program and model.
// Another agent's findings come back as a review card (an Item of kind
// "review" whose Review has an ID) with Send back. A rule on a team's
// agent has its done reports reviewed, at most Rounds rounds.

// What a review looks at.
const (
	ReviewUncommitted = "uncommitted"
	ReviewBranch      = "branch"
	ReviewCommit      = "commit"
)

// ReviewByAdvisor is a rule's reviewer when it is the team's advisor.
const ReviewByAdvisor = "advisor"

// ReviewBy is who reviews: Self, an agent (Session: its id, or
// ReviewByAdvisor), or a new reviewer of Program on Model.
type ReviewBy struct {
	Self    bool
	Session string
	Program string
	Model   string
}

func (b ReviewBy) MarshalJSON() ([]byte, error) {
	switch {
	case b.Self:
		return json.Marshal("self")
	case b.Session != "":
		return json.Marshal(b.Session)
	}
	return json.Marshal(map[string]string{"agent": b.Program, "model": b.Model})
}

func (b *ReviewBy) UnmarshalJSON(raw []byte) error {
	*b = ReviewBy{}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		b.Self, b.Session = s == "self", s
		if b.Self {
			b.Session = ""
		}
		return nil
	}
	var o struct {
		Agent string `json:"agent"`
		Model string `json:"model"`
	}
	err := json.Unmarshal(raw, &o)
	b.Program, b.Model = o.Agent, o.Model
	return err
}

// ReviewInput asks for one review (POST /v1/sessions/{id}/review).
type ReviewInput struct {
	What   string   `json:"what,omitempty"`
	Base   string   `json:"base,omitempty"`
	Commit string   `json:"commit,omitempty"`
	By     ReviewBy `json:"by"`
}

// ReviewRule is "when it reports done, By reviews, at most Rounds rounds"
// on a team's agent (Of; "" the whole team). By is a session id or
// ReviewByAdvisor; empty while the reviewer of Program on Model is still
// to start.
type ReviewRule struct {
	Of      string `json:"of,omitempty"`
	By      string `json:"by,omitempty"`
	Program string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Rounds  int    `json:"rounds,omitempty"`
}

// ReviewRuleInput sets a rule (By is not Self).
type ReviewRuleInput struct {
	By     ReviewBy `json:"by"`
	Rounds int      `json:"rounds,omitempty"`
}

// DefaultReviewRounds is a rule's rounds when none are given.
const DefaultReviewRounds = 2

// ReviewOps are the reviews of sources that have them.
type ReviewOps interface {
	// Review starts a review of the session's changes.
	Review(ctx context.Context, sessionID string, in ReviewInput) error
	// SendBackReview gives a review's findings to the session (its author)
	// as its next message.
	SendBackReview(ctx context.Context, sessionID, reviewID string) error
	// RetryReview asks a review that did not finish again, of the same
	// reviewer, on the same card.
	RetryReview(ctx context.Context, sessionID, reviewID string) error
	// SetReviewRule puts the rule on a team's agent; DropReviewRule takes
	// it off.
	SetReviewRule(ctx context.Context, sessionID string, in ReviewRuleInput) error
	DropReviewRule(ctx context.Context, sessionID string) error
}

// RuleOf is the rule on agent a of task t: its own, else the team's (not
// on its reviewer).
func RuleOf(t *Task, a Agent) (ReviewRule, bool) {
	if t == nil {
		return ReviewRule{}, false
	}
	var team *ReviewRule
	for i, r := range t.Reviews {
		switch r.Of {
		case a.ID:
			return r, true
		case "":
			team = &t.Reviews[i]
		}
	}
	if team == nil || team.By == a.ID || team.By == ReviewByAdvisor && a.Role == RoleAdvisor {
		return ReviewRule{}, false
	}
	return *team, true
}

func (l *Live) Review(ctx context.Context, id string, in ReviewInput) error {
	err := l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/review", in, nil)
	l.notify(Change{Kind: "workspace"}) // a new reviewer joins the team
	return oldHub(err)
}

func (l *Live) SendBackReview(ctx context.Context, id, rid string) error {
	return oldHub(l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/review/"+url.PathEscape(rid)+"/send", struct{}{}, nil))
}

func (l *Live) RetryReview(ctx context.Context, id, rid string) error {
	return oldHub(l.agentd.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/review/"+url.PathEscape(rid)+"/retry", struct{}{}, nil))
}

func (l *Live) SetReviewRule(ctx context.Context, id string, in ReviewRuleInput) error {
	err := l.agentd.do(ctx, http.MethodPut, "/v1/sessions/"+id+"/review-rule", in, nil)
	l.notify(Change{Kind: "workspace"})
	return oldHub(err)
}

func (l *Live) DropReviewRule(ctx context.Context, id string) error {
	err := l.agentd.do(ctx, http.MethodDelete, "/v1/sessions/"+id+"/review-rule", nil, nil)
	l.notify(Change{Kind: "workspace"})
	return oldHub(err)
}

// agentReview folds a notice that carries a review card in (put, or
// updated by its id); false when the notice has none.
func (c *conversation) agentReview(t time.Time, raw json.RawMessage) bool {
	var n struct {
		Message string `json:"message"`
		Review  *struct {
			ID      string `json:"id"`
			By      string `json:"by"`
			Session string `json:"session"`
			Agent   string `json:"agent"`
			Model   string `json:"model"`
			Target  string `json:"target"`
			Status  string `json:"status"`
			Text    string `json:"text"`
			Verdict string `json:"verdict"`
			Error   string `json:"error"`
			Sent    bool   `json:"sent"`
			Auto    bool   `json:"auto"`
			Round   int    `json:"round"`
			Rounds  int    `json:"rounds"`
		} `json:"review"`
	}
	if json.Unmarshal(raw, &n) != nil || n.Review == nil || n.Review.ID == "" {
		return false
	}
	v := n.Review
	r := &Review{ID: v.ID, Target: v.Target, Running: v.Status == "running", Text: v.Text, By: v.By, Program: v.Agent, Model: v.Model,
		Reviewer: v.Session, Verdict: v.Verdict, Error: v.Error, Sent: v.Sent, Auto: v.Auto, Round: v.Round, Rounds: v.Rounds}
	id := "review-" + v.ID
	for i := len(c.items) - 1; i >= 0; i-- {
		if c.items[i].ID == id {
			c.items[i].Review, c.items[i].Text = r, reviewText(r)
			return true
		}
	}
	c.add(Item{ID: id, Kind: "review", Time: t, Review: r, Text: reviewText(r)})
	return true
}

// ── the sample ───────────────────────────────────────────────

func (m *Mock) Review(ctx context.Context, id string, in ReviewInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return fmt.Errorf("no session %s", id)
	}
	target := "the uncommitted changes"
	switch in.What {
	case ReviewBranch:
		target = "the changes against " + in.Base
	case ReviewCommit:
		target = "commit " + in.Commit
	}
	if in.By.Self {
		if a.Program == "codex" { // its own command, as the Hub sends it
			cmd := "/review"
			switch in.What {
			case ReviewBranch:
				cmd = "/review-branch " + in.Base
			case ReviewCommit:
				cmd = "/review-commit " + in.Commit
			}
			m.addItemLocked(id, Item{Kind: "user", Text: cmd})
		} else {
			m.addItemLocked(id, Item{Kind: "user", Text: "[Paddock review] review your own changes: " + target})
		}
		m.notify(Change{Kind: "session", SessionID: id})
		return nil
	}
	by, prog, model := "Reviewer", in.By.Program, in.By.Model
	if r := m.agentLocked(in.By.Session); r != nil {
		by, prog, model = r.Name, r.Program, r.Model
	} else if in.By.Session != "" {
		return errors.New("no such reviewer")
	}
	r := &Review{ID: fmt.Sprintf("rv-%d", len(m.st.sessions[id].Items)+1), Target: target, By: by, Program: prog, Model: model, Verdict: "revise",
		Text: "1. `add.go:3` — Add subtracts: `return a - b` should be `a + b`.\n2. No test covers a negative operand; add one to `add_test.go`."}
	m.addItemLocked(id, Item{Kind: "review", Review: r, Text: reviewText(r)})
	m.notify(Change{Kind: "session", SessionID: id})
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
			m.addItemLocked(id, Item{Kind: "user", Text: "[Paddock review] Findings of " + r.By + "'s review of " + r.Target + ":\n\n" + r.Text})
			m.notify(Change{Kind: "session", SessionID: id})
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
			d.Items[i].Text = reviewText(r)
			m.notify(Change{Kind: "session", SessionID: id})
			return nil
		}
	}
	return fmt.Errorf("no review %s that did not finish", rid)
}

func (m *Mock) SetReviewRule(ctx context.Context, id string, in ReviewRuleInput) error {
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
	r := ReviewRule{Of: id, By: in.By.Session, Program: in.By.Program, Model: in.By.Model, Rounds: in.Rounds}
	if r.Rounds <= 0 {
		r.Rounds = DefaultReviewRounds
	}
	t.Reviews = append(dropRule(t.Reviews, id), r)
	m.notify(Change{Kind: "workspace"})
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
	m.notify(Change{Kind: "workspace"})
	return nil
}

func dropRule(rs []ReviewRule, of string) []ReviewRule {
	var out []ReviewRule
	for _, r := range rs {
		if r.Of != of {
			out = append(out, r)
		}
	}
	return out
}
