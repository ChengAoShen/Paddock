package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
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

// ── the sample ───────────────────────────────────────────────
