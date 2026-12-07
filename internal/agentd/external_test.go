package agentd

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/acp"
)

func limitItem(id string) Approval {
	return Approval{ID: id, Type: ApprovalWorkflowLimit, Project: "p1", Team: "t1",
		ToolCall: acp.ToolCall{Title: "Loop reached its limit. Continue?"},
		Options: []acp.PermissionOption{
			{OptionID: "continue", Name: "Continue", Kind: acp.AllowOnce},
			{OptionID: "stop", Name: "Stop", Kind: acp.RejectOnce},
		}}
}

func TestExternalApprovals(t *testing.T) {
	e := newPolicyEnv(t)
	m := e.m
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	feed := m.ApprovalFeed(ctx)
	if ev := <-feed; ev.Kind != FeedSnapshot {
		t.Fatalf("first feed event %s", ev.Kind)
	}

	var mu sync.Mutex
	got := map[string]AnswerRequest{}
	answer := func(_ context.Context, a Approval, req AnswerRequest) (Resolution, error) {
		mu.Lock()
		defer mu.Unlock()
		if a.ID == "bad" {
			return Resolution{}, errors.New("engine says no")
		}
		got[a.ID] = req
		return Resolution{}, nil
	}
	if err := m.AddExternal(Approval{ID: "x", Type: ApprovalPermission, Options: limitItem("x").Options}, answer); err == nil {
		t.Fatal("reserved type accepted")
	}
	for _, id := range []string{"a", "b", "c", "bad"} {
		if err := m.AddExternal(limitItem(id), answer); err != nil {
			t.Fatal(err)
		}
	}
	next := func(kind string) FeedEvent {
		t.Helper()
		for {
			select {
			case ev := <-feed:
				if ev.Kind == kind {
					return ev
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("no %s event", kind)
			}
		}
	}
	next(FeedApproval)
	if n := len(m.Approvals()); n != 4 {
		t.Fatalf("queue has %d items", n)
	}

	// Batch selectors that do not name the type never pick them, even a
	// rejection; one that names it does.
	res, err := m.AnswerBatch(ctx, BatchRequest{Select: &Selector{All: true}, AnswerRequest: AnswerRequest{Decision: "allow"}})
	if err != nil || len(res.Answered) != 0 || len(res.Skipped) != 4 {
		t.Fatalf("allow all: %+v %v", res, err)
	}
	res, _ = m.AnswerBatch(ctx, BatchRequest{Select: &Selector{All: true}, AnswerRequest: AnswerRequest{Decision: "reject"}})
	if len(res.Answered) != 0 {
		t.Fatalf("reject all answered %v", res.Answered)
	}
	// Only a person: Paddock's own answers (rules, bypass) are refused.
	if err := m.AnswerWith(ctx, "a", AnswerRequest{Decision: "allow", By: "rule", RuleID: "r1"}); err == nil {
		t.Fatal("rule answered a limit item")
	}
	// "always" is once (no rule made).
	if err := m.AnswerWith(ctx, "a", AnswerRequest{Decision: "always"}); err != nil {
		t.Fatal(err)
	}
	if r := next(FeedResolved); !strings.Contains(string(r.Data), `"option_id":"continue"`) {
		t.Fatalf("resolved %s", r.Data)
	}
	if rules, _ := e.db.Rules(); len(rules) != 0 {
		t.Fatalf("rules made: %+v", rules)
	}
	res, _ = m.AnswerBatch(ctx, BatchRequest{Select: &Selector{Type: ApprovalWorkflowLimit, Project: "p1"}, AnswerRequest: AnswerRequest{Decision: "stop"}})
	if len(res.Answered) != 2 || len(res.Failed) != 1 || res.Failed[0].ID != "bad" {
		t.Fatalf("typed batch: %+v", res)
	}
	mu.Lock()
	if got["a"].Decision != "continue" || got["b"].Decision != "stop" || got["c"].By != "batch" {
		t.Fatalf("answers %+v", got)
	}
	mu.Unlock()
	// A failed answer leaves the item pending; withdrawing drops it.
	if q := m.Approvals(); len(q) != 1 || q[0].ID != "bad" {
		t.Fatalf("left %+v", q)
	}
	if !m.RemoveExternal("bad", Resolution{Outcome: "selected", OptionID: "stop"}) || m.RemoveExternal("bad", Resolution{}) {
		t.Fatal("remove")
	}
	if len(m.Approvals()) != 0 {
		t.Fatal("queue not empty")
	}
}
