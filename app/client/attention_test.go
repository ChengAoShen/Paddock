package client

import (
	"context"
	"testing"
	"time"
)

func TestDeriveAttentionAndFilters(t *testing.T) {
	now := time.Now().UTC()
	w := &Workspace{
		Updated:  now,
		Projects: []Project{{ID: "p1", Name: "Paddock"}},
		Tasks: []Task{
			{ID: "t1", ProjectID: "p1", Title: "Ship feature", Lead: "a1"},
			{ID: "t2", ProjectID: "p1", Title: "Ready for review", Lead: "a2"},
			{ID: "t3", ProjectID: "p1", Title: "Already accepted", Lead: "a3", Accepted: now},
		},
		Agents: []Agent{
			{ID: "a1", TaskID: "t1", Name: "Backend", Role: RoleLead, Status: StatusIdle, ReportStatus: "blocked", ReportSummary: "Waiting on key", Updated: now.Add(-5 * time.Minute)},
			{ID: "a_sub", TaskID: "t1", Name: "Sub", Role: RoleSubagent, Status: StatusError, Error: "sub error", Updated: now},
			{ID: "a_run", TaskID: "t1", Name: "Worker", Role: RoleWorker, Status: StatusRunning, Updated: now},
			{ID: "a2", TaskID: "t2", Name: "Writer", Role: RoleLead, Status: StatusDone, ReportStatus: "done", Updated: now.Add(-2 * time.Minute)},
			{ID: "a3", TaskID: "t3", Name: "Done", Role: RoleLead, Status: StatusDone, ReportStatus: "done", Updated: now.Add(-1 * time.Minute)},
		},
		Approvals: []Approval{
			{ID: "ap1", SessionID: "a1", TaskID: "t1", Agent: "Backend", Kind: "permission", Title: "Run deploy", Danger: true, Created: now.Add(-1 * time.Minute)},
			{ID: "ap2", SessionID: "a_run", TaskID: "t1", Agent: "Worker", Kind: "question", Title: "Which color?", Created: now.Add(-10 * time.Minute)},
		},
		Deliverables: []Deliverable{
			{ID: "d1", TaskID: "t2", Title: "Report.md", Presented: true},
		},
	}

	items := DeriveAttention(w)
	total, approvals, blocked, deadline, review := AttentionCounts(items)
	if total != 4 || approvals != 2 || blocked != 1 || deadline != 0 || review != 1 {
		t.Fatalf("counts = (%d,%d,%d,%d,%d), items=%+v", total, approvals, blocked, deadline, review, items)
	}
	if items[0].ID != "approval:ap1" || !items[0].HighRisk {
		t.Errorf("expected high-risk approval first, got %+v", items[0])
	}
	if items[1].ID != "approval:ap2" || items[2].ID != "blocked:a1" || items[3].ID != "review:team:t2" {
		t.Errorf("unexpected order: %+v", items)
	}
	w.Attention = items
	if got := AttentionForSession(w, "a1"); len(got) != 2 {
		t.Errorf("AttentionForSession(a1) = %d, want 2", len(got))
	}
	if got := AttentionForTask(w, "t2"); len(got) != 1 || got[0].DeliverableID != "d1" {
		t.Errorf("AttentionForTask(t2) = %+v", got)
	}
}

func TestGatewayAccountCostTierAndMockPoolSummary(t *testing.T) {
	gs := GatewayStatus{
		Providers: []GatewayProvider{{
			ID: "codex", Kind: "codex",
			Accounts: []GatewayAccount{{
				ID: "a1", Label: "me@example.com",
				CostTier: "expiring_sub", TierLabel: "expiring_sub", TierReason: "resets in 1.5h (70% left)",
				LongWindowProtected: true, OffPeak: true, IdleExpiring: true,
			}},
		}},
	}
	accts := gs.Accounts()
	if len(accts) != 1 {
		t.Fatalf("got %d accounts", len(accts))
	}
	a := accts[0]
	if a.CostTier != "expiring_sub" || !a.LongWindowProtected || !a.OffPeak || !a.IdleExpiring || a.TierReason == "" {
		t.Fatalf("cost tier fields lost: %+v", a)
	}

	m := NewMock(false)
	defer m.Close()
	ws, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Attention) == 0 {
		t.Errorf("mock workspace should populate unified Attention queue")
	}
	sum, err := m.PoolSummary(context.Background())
	if err != nil || len(sum.Providers) == 0 {
		t.Fatalf("mock PoolSummary: %+v %v", sum, err)
	}
	tr, err := m.TryRouteForHarness(context.Background(), "group/auto", "codex", "tools")
	if err != nil || tr == nil {
		t.Fatalf("mock TryRouteForHarness: %+v %v", tr, err)
	}
}

func TestMessageDoesNotRequireTaskAttention(t *testing.T) {
	w := &Workspace{Attention: []AttentionItem{{Kind: AttentionMessage, TaskID: "work", SessionID: "lead"}}}
	if HasTaskAttention(w, "work") || len(AttentionForSession(w, "lead")) != 1 {
		t.Fatalf("unread message must appear only as a message: %+v", w.Attention)
	}
	w.Attention = append(w.Attention, AttentionItem{Kind: AttentionReview, TaskID: "work"})
	if HasTaskAttention(w, "work") || NeedsYouCount(w.Attention) != 0 {
		t.Fatal("finished work awaiting review is 待验收, not needs you")
	}
	w.Attention = append(w.Attention, AttentionItem{Kind: AttentionApproval, TaskID: "work"})
	if !HasTaskAttention(w, "work") || NeedsYouCount(w.Attention) != 1 {
		t.Fatal("an approval needs you")
	}
}
