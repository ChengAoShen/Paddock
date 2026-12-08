package client

import (
	"context"
	"testing"
	"time"
)

func TestCronNext(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 30, 0, 0, time.UTC) // a Friday
	for expr, want := range map[string]string{
		"0 3 * * *":    "2026-12-05 03:00",
		"*/15 * * * *": "2026-12-04 10:45",
		"0 9 * * 1-5":  "2026-12-07 09:00",
		"0 */6 * * *":  "2026-12-04 12:00",
		"30 8 1 * *":   "2027-01-01 08:30",
		"0 0 * * 7":    "2026-12-06 00:00",
	} {
		c, err := ParseCron(expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if got := c.Next(at).Format("2006-01-02 15:04"); got != want {
			t.Errorf("%s: next %s, want %s", expr, got, want)
		}
	}
	for _, bad := range []string{"", "* * * *", "61 * * * *", "*/0 * * * *", "a b c d e"} {
		if _, err := ParseCron(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestMockWorkflows(t *testing.T) {
	m := NewMock(false)
	ctx := context.Background()
	list, err := m.Workflows(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("seeded workflows: %v %+v", err, list)
	}
	kinds := map[string]bool{}
	for _, wf := range list {
		kinds[wf.Kind] = true
	}
	for _, k := range []string{WorkflowSchedule, WorkflowTrigger, WorkflowWatch, WorkflowLoop} {
		if !kinds[k] {
			t.Errorf("no seeded %s", k)
		}
	}

	w0, _ := m.Workspace(ctx)
	for _, tk := range w0.Tasks {
		if tk.ID == "t-loop" && (len(tk.Badges) != 1 || tk.Badges[0] != "loop" || tk.Workflow != "wf-loop") {
			t.Errorf("loop tree badges: %+v", tk)
		}
	}

	// The loop is at round 3 of 5: two more rounds, then it asks.
	m.mu.Lock()
	wf := m.workflowLocked("wf-loop")
	now := time.Now()
	for range 2 {
		if err := m.nextRoundLocked(wf, now); err != nil {
			t.Fatal(err)
		}
	}
	if wf.Round != 5 || wf.Status != StatusRunning {
		t.Fatalf("after two rounds: %+v", wf)
	}
	_ = m.nextRoundLocked(wf, now)
	m.mu.Unlock()
	w, _ := m.Workspace(ctx)
	var ask *Approval
	for i, a := range w.Approvals {
		if a.Kind == "workflow_limit" {
			ask = &w.Approvals[i]
		}
	}
	if ask == nil || ask.Title != "The loop reached its limit of 5 rounds. Go on?" || ask.Limit == nil || ask.Limit.Limit != "iterations" || ask.Limit.Max != 5 || len(ask.Options) != 2 || ask.TaskID != "t-loop" {
		t.Fatalf("continue approval: %+v", ask)
	}
	// The rounds chain through ParentID.
	byID := map[string]Agent{}
	for _, a := range w.Agents {
		byID[a.ID] = a
	}
	last := byID[ask.SessionID]
	if last.Iteration != 5 || byID[last.ParentID].Iteration != 4 {
		t.Fatalf("chain: %+v parent %+v", last, byID[last.ParentID])
	}
	if err := m.Answer(ctx, ask.ID, "continue"); err != nil {
		t.Fatal(err)
	}
	list, _ = m.Workflows(ctx)
	for _, wf := range list {
		if wf.ID == "wf-loop" && (wf.Status != StatusRunning || wf.Round != 6 || wf.Limits.MaxRounds <= 5) {
			t.Fatalf("after continue: %+v", wf)
		}
	}

	// Pause, run now, disable; a webhook trigger gets its URL.
	if err := m.Pause(ctx, "wf-deps", true); err != nil {
		t.Fatal(err)
	}
	if err := m.RunNow(ctx, "wf-deps"); err != nil {
		t.Fatal(err)
	}
	if err := m.Disable(ctx, "wf-ci", true); err != nil {
		t.Fatal(err)
	}
	if err := m.RunNow(ctx, "wf-ci"); err == nil {
		t.Fatal("a disabled workflow ran")
	}
	hook, err := m.StartWorkflow(ctx, WorkflowSpec{Kind: WorkflowTrigger, Title: "Review PRs", ProjectPath: "~/Projects/Paddock",
		Members: []Member{{Program: "claude"}}, Trigger: &TriggerSpec{Source: "webhook"}})
	if err != nil || hook.WebhookURL == "" {
		t.Fatalf("webhook: %v %+v", err, hook)
	}
	list, _ = m.Workflows(ctx)
	for _, wf := range list {
		switch wf.ID {
		case "wf-deps":
			if !wf.Paused || wf.Runs[0].Trigger != "manual" || wf.TaskID == "" {
				t.Errorf("deps: %+v", wf)
			}
		case "wf-ci":
			if !wf.Disabled {
				t.Errorf("ci: %+v", wf)
			}
		}
	}
	if _, err := m.StartWorkflow(ctx, WorkflowSpec{Kind: WorkflowSchedule, Title: "x", ProjectPath: "~/p", Members: []Member{{Program: "claude"}}, Cron: "nope"}); err == nil {
		t.Error("a bad cron was accepted")
	}
}
