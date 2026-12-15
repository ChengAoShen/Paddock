package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// The live source asks the Hub for a review with what and who in the
// Hub's words, sends the findings back, sets and drops the rule, and
// sends a new team's rule.
func TestLiveReviewAPI(t *testing.T) {
	var mu sync.Mutex
	bodies := map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies[r.Method+" "+r.URL.Path] = string(b)
		mu.Unlock()
		if r.URL.Path == "/v1/teams" {
			io.WriteString(w, `{"id":"t1","lead":"s1"}`)
			return
		}
		io.WriteString(w, `{"ok":true}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	defer l.Close()
	ctx := context.Background()
	for _, c := range []struct {
		in   ReviewInput
		want string
	}{
		{ReviewInput{What: ReviewUncommitted, By: ReviewBy{Self: true}}, `{"what":"uncommitted","by":"self"}`},
		{ReviewInput{What: ReviewBranch, Base: "main", By: ReviewBy{Session: "s2"}}, `{"what":"branch","base":"main","by":"s2"}`},
		{ReviewInput{What: ReviewCommit, Commit: "abc", By: ReviewBy{Program: "codex", Model: "gpt-6"}}, `{"what":"commit","commit":"abc","by":{"agent":"codex","model":"gpt-6"}}`},
	} {
		if err := l.Review(ctx, "s1", c.in); err != nil {
			t.Fatal(err)
		}
		if got := bodies["POST /v1/sessions/s1/review"]; got != c.want {
			t.Errorf("review body %s, want %s", got, c.want)
		}
	}
	if err := l.SendBackReview(ctx, "s1", "rv-1"); err != nil {
		t.Fatal(err)
	}
	if err := l.SetReviewRule(ctx, "s1", ReviewRuleInput{By: ReviewBy{Session: ReviewByAdvisor}, Rounds: 3}); err != nil {
		t.Fatal(err)
	}
	if err := l.DropReviewRule(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.CreateTask(ctx, NewTask{Prompt: "x", ProjectPath: "/src/x", Members: []Member{{Program: "codex"}},
		Review: &ReviewRuleInput{By: ReviewBy{Program: "claude"}, Rounds: 2}}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, k := range []string{"POST /v1/sessions/s1/review/rv-1/send", "PUT /v1/sessions/s1/review-rule", "DELETE /v1/sessions/s1/review-rule"} {
		if _, ok := bodies[k]; !ok {
			t.Errorf("no %s (%v)", k, bodies)
		}
	}
	if got := bodies["PUT /v1/sessions/s1/review-rule"]; got != `{"by":"advisor","rounds":3}` {
		t.Errorf("rule %s", got)
	}
	var team struct {
		Review json.RawMessage `json:"review"`
	}
	_ = json.Unmarshal([]byte(bodies["POST /v1/teams"]), &team)
	if string(team.Review) != `{"by":{"agent":"claude","model":""},"rounds":2}` {
		t.Errorf("team review %s", team.Review)
	}
}

// A review card comes as a notice and is updated in place by its id: the
// running card becomes the done one, then says it was sent.
func TestReviewCardFold(t *testing.T) {
	c := &conversation{}
	ev := func(status string, sent bool) AgentdEvent {
		b, _ := json.Marshal(map[string]any{"message": "Review by Reviewer", "review": map[string]any{"id": "rv-1", "by": "Reviewer",
			"session": "s9", "agent": "codex", "target": "the uncommitted changes", "status": status, "text": "1. a bug", "verdict": "revise", "sent": sent}})
		return AgentdEvent{Kind: "notice", Time: time.Now(), Data: b}
	}
	c.Apply(ev("running", false), nil)
	c.Apply(ev("done", false), nil)
	c.Apply(ev("done", true), nil)
	if len(c.Items()) != 1 {
		t.Fatalf("items %+v", c.Items())
	}
	r := c.Items()[0].Review
	if c.Items()[0].Kind != "review" || r == nil || r.Running || !r.Sent || r.By != "Reviewer" || r.Program != "codex" || r.Text != "1. a bug" || r.ID != "rv-1" {
		t.Fatalf("card %+v", r)
	}
}

// The rule on an agent: its own before the team's; the team's is not on
// its reviewer, nor the advisor's on the advisor.
func TestRuleOf(t *testing.T) {
	task := &Task{Reviews: []ReviewRule{{By: "rv", Rounds: 2}, {Of: "a2", By: "a3", Rounds: 1}}}
	if r, ok := RuleOf(task, Agent{ID: "a1"}); !ok || r.By != "rv" {
		t.Fatalf("team rule %+v", r)
	}
	if r, ok := RuleOf(task, Agent{ID: "a2"}); !ok || r.By != "a3" {
		t.Fatalf("own rule %+v", r)
	}
	if _, ok := RuleOf(task, Agent{ID: "rv"}); ok {
		t.Fatal("a rule on its own reviewer")
	}
	adv := &Task{Reviews: []ReviewRule{{By: ReviewByAdvisor}}}
	if _, ok := RuleOf(adv, Agent{ID: "x", Role: RoleAdvisor}); ok {
		t.Fatal("a rule on the advisor")
	}
}
