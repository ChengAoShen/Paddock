package sample

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
)

func sampleSummary(t *testing.T, m *Mock, id string) client.TaskSummary {
	t.Helper()
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range w.Tasks {
		if task.ID == id {
			return client.Summarize(w, task, time.Now())
		}
	}
	t.Fatalf("no task %s", id)
	return client.TaskSummary{}
}

// The sample's teams land where the board's columns put them, saying what
// waits, what runs and what is done in the agents' own words.
func TestSummarizeSample(t *testing.T) {
	m := New(false)
	defer m.Close()

	pk := sampleSummary(t, m, "t-passkey")
	if pk.Phase != client.PhaseNeeds {
		t.Fatalf("passkey phase %q", pk.Phase)
	}
	npm := false
	for _, n := range pk.Needs {
		npm = npm || n.Kind == client.NeedApproval && n.Approval != nil && strings.Contains(n.Text, "npm install")
	}
	if pk.Needs[0].Kind != client.NeedApproval || !npm {
		t.Fatalf("needs %+v", pk.Needs)
	}
	if pk.Members < 4 || pk.Working < 3 || pk.Deliverables == 0 || pk.CostUSD <= 0 {
		t.Fatalf("passkey counts %+v", pk)
	}
	if pk.WorkTime <= 0 || pk.WaitTime <= 0 {
		t.Fatalf("passkey times: work %v wait %v", pk.WorkTime, pk.WaitTime)
	}
	if pk.Step == "" || strings.Contains(pk.Step, "Add passkey sign-in next to") {
		t.Fatalf("step %q (never the prompt)", pk.Step)
	}

	pr := sampleSummary(t, m, "t-pricing")
	quota := false
	for _, n := range pr.Needs {
		quota = quota || n.Kind == client.NeedQuota && n.AgentID == "a-pv-kimi"
	}
	if !quota || pr.Merged != 1 {
		t.Fatalf("pricing %+v", pr)
	}

	fl := sampleSummary(t, m, "t-flaky")
	if fl.Phase != client.PhaseAccept || fl.ReportStatus != "done" || !strings.Contains(fl.Report, "mutex") || fl.Deliverables != 1 {
		t.Fatalf("flaky %+v", fl)
	}
	if err := m.AcceptTask(context.Background(), "t-flaky", true); err != nil {
		t.Fatal(err)
	}
	if fl = sampleSummary(t, m, "t-flaky"); fl.Phase != client.PhaseFinished || !fl.Accepted {
		t.Fatalf("accepted flaky %+v", fl)
	}
	// New work reopens it.
	if err := m.SendTeam(context.Background(), "t-flaky", "", "Also cover the retry path"); err != nil {
		t.Fatal(err)
	}
	if fl = sampleSummary(t, m, "t-flaky"); fl.Accepted {
		t.Fatal("still accepted after new work")
	}

	if d := sampleSummary(t, m, "t-docs"); d.Phase != client.PhaseFinished {
		t.Fatalf("stopped task phase %q", d.Phase)
	}
	if ci := sampleSummary(t, m, "t-ci"); ci.Phase != client.PhaseWorking {
		t.Fatalf("queued task phase %q", ci.Phase)
	}
}

func TestTimelineEventsSample(t *testing.T) {
	m := New(false)
	defer m.Close()
	w, _ := m.Workspace(context.Background())
	kinds := map[string]int{}
	for _, e := range client.TimelineEvents(w, time.Now().Add(-4*time.Hour)) {
		kinds[e.Kind]++
	}
	if kinds[client.EventDelegated] < 3 || kinds[client.EventDone] < 2 || kinds[client.EventMerged] != 1 {
		t.Fatalf("%v", kinds)
	}
}
