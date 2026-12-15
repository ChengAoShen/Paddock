package sample

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
)

func TestMockAttentionAndFilters(t *testing.T) {
	now := time.Now().UTC()
	w := &client.Workspace{
		Updated:  now,
		Projects: []client.Project{{ID: "p1", Name: "Paddock"}},
		Tasks: []client.Task{
			{ID: "t1", ProjectID: "p1", Title: "Ship feature", Lead: "a1"},
			{ID: "t2", ProjectID: "p1", Title: "Ready for review", Lead: "a2"},
			{ID: "t3", ProjectID: "p1", Title: "Already accepted", Lead: "a3", Accepted: now},
		},
		Agents: []client.Agent{
			{ID: "a1", TaskID: "t1", Name: "Backend", Role: client.RoleLead, Status: client.StatusIdle, ReportStatus: "blocked", ReportSummary: "Waiting on key", Updated: now.Add(-5 * time.Minute)},
			{ID: "a_sub", TaskID: "t1", Name: "Sub", Role: client.RoleSubagent, Status: client.StatusError, Error: "sub error", Updated: now},
			{ID: "a_run", TaskID: "t1", Name: "Worker", Role: client.RoleWorker, Status: client.StatusRunning, Updated: now},
			{ID: "a2", TaskID: "t2", Name: "Writer", Role: client.RoleLead, Status: client.StatusDone, ReportStatus: "done", Updated: now.Add(-2 * time.Minute)},
			{ID: "a3", TaskID: "t3", Name: "Done", Role: client.RoleLead, Status: client.StatusDone, ReportStatus: "done", Updated: now.Add(-1 * time.Minute)},
		},
		Approvals: []client.Approval{
			{ID: "ap1", SessionID: "a1", TaskID: "t1", Agent: "Backend", Kind: "permission", Title: "Run deploy", Danger: true, Created: now.Add(-1 * time.Minute)},
			{ID: "ap2", SessionID: "a_run", TaskID: "t1", Agent: "Worker", Kind: "question", Title: "Which color?", Created: now.Add(-10 * time.Minute)},
		},
		Deliverables: []client.Deliverable{
			{ID: "d1", TaskID: "t2", Title: "Report.md", Presented: true},
		},
	}

	client.DeriveStates(w) // as the sample fills its states before its queue
	items := mockAttention(w)
	total, approvals, blocked, deadline, review := client.AttentionCounts(items)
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
	if got := client.AttentionForSession(w, "a1"); len(got) != 2 {
		t.Errorf("AttentionForSession(a1) = %d, want 2", len(got))
	}
	if got := client.AttentionForTask(w, "t2"); len(got) != 1 || got[0].DeliverableID != "d1" {
		t.Errorf("AttentionForTask(t2) = %+v", got)
	}
}

func TestGatewayAccountCostTierAndMockPoolSummary(t *testing.T) {
	gs := client.GatewayStatus{
		Providers: []client.GatewayProvider{{
			ID: "codex", Kind: "codex",
			Accounts: []client.GatewayAccount{{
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

	m := New(false)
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
