package team

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

func TestHubAttentionFourClassesAndRedLines(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()

	proj, err := e.h.db.ProjectFor(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.db.CreateTeam(store.Team{ID: "team1", Project: proj.ID, Title: "Fix auth", Name: "Fix auth", Lead: "s_lead", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	// Blocked agent
	if err := putLive(e.h, store.Session{
		ID: "s_blocked", Team: "team1", Kind: store.KindAgent, Name: "Backend",
		Status: "idle", ReportStatus: "blocked", ReportSummary: "Need production API key",
		Updated: now.Add(-10 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	// Archived/hidden blocked agent MUST NEVER appear in Attention!
	if err := putLive(e.h, store.Session{
		ID: "s_hidden", Team: "team1", Kind: store.KindAgent, Name: "Old",
		Status: "idle", ReportStatus: "blocked", ReportSummary: "Should stay hidden",
		Updated: now.Add(-20 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.h.db.SetArchived([]string{"s_hidden"}, true); err != nil {
		t.Fatal(err)
	}
	// Ended subagent MUST NEVER appear in Attention!
	if err := putLive(e.h, store.Session{
		ID: "s_sub", Team: "team1", Parent: "s_blocked", Kind: store.KindSubagent, Name: "Sub",
		Status: "error", ReportStatus: "failed", ReportSummary: "sub failed",
		Updated: now,
	}); err != nil {
		t.Fatal(err)
	}
	// Internal agent-to-agent message MUST NEVER appear in Attention!
	if _, err := e.h.db.Send(store.BusMessage{
		Team: "team1", From: "s_blocked", To: "s_lead", Text: "internal chatter", Created: now,
	}, []string{"s_lead"}); err != nil {
		t.Fatal(err)
	}

	// Second team: finished work. There is no acceptance (0.0.23): it is
	// not in Attention.
	if _, err := e.h.db.CreateTeam(store.Team{ID: "team2", Project: proj.ID, Title: "Build report", Name: "Build report", Lead: "s_done", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	if err := putLive(e.h, store.Session{
		ID: "s_done", Team: "team2", Kind: store.KindAgent, Name: "Writer",
		Status: "idle", ReportStatus: "done", ReportSummary: "Report ready",
		Updated: now.Add(-5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	// Third team: its lead reported done; a late failed report MUST NOT
	// appear in Attention!
	if _, err := e.h.db.CreateTeam(store.Team{ID: "team3", Project: proj.ID, Title: "Done work", Name: "Done work", Lead: "s_acc", Status: store.TeamDone}); err != nil {
		t.Fatal(err)
	}
	if err := putLive(e.h, store.Session{
		ID: "s_acc", Team: "team3", Kind: store.KindAgent, Name: "Done",
		Status: "idle", ReportStatus: "done", Updated: now.Add(-2 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.db.UpdateSession("s_acc", func(row *store.Session) {
		row.ReportStatus, row.ReportSummary = "failed", "late report after done"
	}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []store.Session{
		{ID: "advisor-error", Team: "team1", Kind: store.KindAdvisor, Status: "error"},
		{ID: "secretary-error", Kind: store.KindSecretary, Status: "error"},
	} {
		if err := putLive(e.h, row); err != nil {
			t.Fatal(err)
		}
	}

	// Pending external approval (high risk via workflow_limit) + routine approval.
	noopAnswer := func(context.Context, agentd.Approval, agentd.AnswerRequest) (agentd.Resolution, error) {
		return agentd.Resolution{Outcome: "selected"}, nil
	}
	if err := e.m.AddExternal(agentd.Approval{
		ID:      "ap_routine",
		Type:    "custom_review",
		Session: "s_lead",
		Facts:   agentd.Facts{Title: "Routine check"},
		Options: []acp.PermissionOption{{OptionID: "allow", Kind: acp.AllowOnce, Name: "Allow"}},
		Created: now.Add(-30 * time.Minute),
	}, noopAnswer); err != nil {
		t.Fatal(err)
	}
	if err := e.m.AddExternal(agentd.Approval{
		ID:      "ap_high",
		Type:    agentd.ApprovalWorkflowLimit,
		Session: "s_lead",
		Facts:   agentd.Facts{Title: "Workflow budget limit hit"},
		Options: []acp.PermissionOption{{OptionID: "allow", Kind: acp.AllowOnce, Name: "Continue"}},
		Created: now.Add(-1 * time.Minute),
	}, noopAnswer); err != nil {
		t.Fatal(err)
	}

	// Plug in a deadline risk via SetDeadlineRisks.
	e.h.SetDeadlineRisks(func() []AttentionItem {
		return []AttentionItem{{
			ID:      "deadline:ev1",
			Title:   "Weekly release deadline at risk",
			Detail:  "Due in 2h, estimated 4h remaining",
			Created: now.Add(-3 * time.Minute),
		}}
	})

	// Query via HTTP GET /v1/attention.
	resp, err := http.Get(e.api.URL + "/v1/attention")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/attention status = %d", resp.StatusCode)
	}
	var got []AttentionItem
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}

	wantIDs := []string{
		"approval:ap_high",
		"approval:ap_routine",
		"blocked:s_blocked",
		"deadline:ev1",
	}
	if len(got) != len(wantIDs) {
		t.Fatalf("got %d attention items (%+v), want %d (%v)", len(got), got, len(wantIDs), wantIDs)
	}
	for i, w := range wantIDs {
		if got[i].ID != w {
			t.Errorf("item[%d].ID = %q (kind=%s), want %q", i, got[i].ID, got[i].Kind, w)
		}
	}
	if !got[0].HighRisk || got[1].HighRisk {
		t.Errorf("high risk ordering wrong: [0]=%v [1]=%v", got[0].HighRisk, got[1].HighRisk)
	}
	// The Hub says which items wait on the person: all of these.
	for _, it := range got {
		if !it.NeedsYou {
			t.Errorf("%s: needs_you %v", it.ID, it.NeedsYou)
		}
	}

	// The snapshot carries the same queue and its one number, so the App
	// reads them with the states (snapshot version 2).
	var snap Snapshot
	e.get(t, "/v1/snapshot", &snap)
	if snap.Version < 2 || len(snap.Attention) != len(got) || snap.NeedsYou != 4 {
		t.Fatalf("snapshot v%d: %d items, needs you %d; want %d items, 4", snap.Version, len(snap.Attention), snap.NeedsYou, len(got))
	}
	for i := range got {
		if snap.Attention[i].ID != got[i].ID || snap.Attention[i].NeedsYou != got[i].NeedsYou {
			t.Errorf("snapshot item %d = %+v, want %+v", i, snap.Attention[i], got[i])
		}
	}
}

func TestHumanMessageAttentionReadAndArchived(t *testing.T) {
	e := newEnv(t)
	const team, lead = "messages-team", "messages-lead"
	if _, err := e.h.db.CreateTeam(store.Team{ID: team, Lead: lead, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	if err := putLive(e.h, store.Session{ID: lead, Team: team, Role: "lead", Kind: store.KindAgent, Status: "running"}); err != nil {
		t.Fatal(err)
	}
	send := func(to string) store.BusMessage {
		t.Helper()
		m, err := e.h.db.Send(store.BusMessage{Team: team, From: lead, To: to, Text: "hello"}, []string{store.ToHuman})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	send(store.ToAll)
	if items := e.h.Attention(); len(items) != 0 {
		t.Fatalf("broadcast produced human attention: %+v", items)
	}
	send(store.ToHuman)
	msg := send(store.ToHuman)
	// Each unread message is its own item; reading the newest reads the
	// sender's earlier ones too.
	if items := e.h.Attention(); len(items) != 2 || items[0].Kind != AttentionMessage || items[1].ID != fmt.Sprintf("message:%d", msg.ID) {
		t.Fatalf("direct message attention: %+v", items)
	}
	// An agent's message waits on the person until read; a report does not.
	if items := e.h.Attention(); !items[0].NeedsYou || NeedsYouCount(items) != 2 {
		t.Fatalf("a message to the person does not need them: %+v", items)
	}
	if askedYou(AttentionItem{Kind: AttentionMessage, SubKind: "report"}) {
		t.Fatal("a report needs the person")
	}
	ts, err := e.h.TeamStatus(team)
	if err != nil || ts.State != "working" || ts.UnreadForYou != 2 {
		t.Fatalf("message changed team state: %+v, %v", ts, err)
	}
	e.post(t, "/v1/inbox/read", map[string][]int64{"ids": {msg.ID}}, nil)
	if items := e.h.Attention(); len(items) != 0 {
		t.Fatalf("read message still visible: %+v", items)
	}
	send(store.ToHuman)
	if err := e.h.db.SetArchived([]string{lead}, true); err != nil {
		t.Fatal(err)
	}
	if items := e.h.Attention(); len(items) != 0 {
		t.Fatalf("archived team still visible: %+v", items)
	}
	if tasks := e.h.Snapshot().Tasks; len(tasks) != 0 {
		t.Fatalf("archived task in snapshot: %+v", tasks)
	}
}
