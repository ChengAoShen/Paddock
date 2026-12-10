package client

import (
	"context"
	"strings"
	"testing"
	"time"
)

func sampleSummary(t *testing.T, m *Mock, id string) TaskSummary {
	t.Helper()
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range w.Tasks {
		if task.ID == id {
			return Summarize(w, task, time.Now())
		}
	}
	t.Fatalf("no task %s", id)
	return TaskSummary{}
}

// The sample's teams land where the board's columns put them, saying what
// waits, what runs and what is done in the agents' own words.
func TestSummarizeSample(t *testing.T) {
	m := NewMock(false)
	defer m.Close()

	pk := sampleSummary(t, m, "t-passkey")
	if pk.Phase != PhaseNeeds {
		t.Fatalf("passkey phase %q", pk.Phase)
	}
	npm := false
	for _, n := range pk.Needs {
		npm = npm || n.Kind == NeedApproval && n.Approval != nil && strings.Contains(n.Text, "npm install")
	}
	if pk.Needs[0].Kind != NeedApproval || !npm {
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
		quota = quota || n.Kind == NeedQuota && n.AgentID == "a-pv-kimi"
	}
	if !quota || pr.Merged != 1 {
		t.Fatalf("pricing %+v", pr)
	}

	fl := sampleSummary(t, m, "t-flaky")
	if fl.Phase != PhaseAccept || fl.ReportStatus != "done" || !strings.Contains(fl.Report, "mutex") || fl.Deliverables != 1 {
		t.Fatalf("flaky %+v", fl)
	}
	if err := m.AcceptTask(context.Background(), "t-flaky", true); err != nil {
		t.Fatal(err)
	}
	if fl = sampleSummary(t, m, "t-flaky"); fl.Phase != PhaseFinished || !fl.Accepted {
		t.Fatalf("accepted flaky %+v", fl)
	}
	// New work reopens it.
	if err := m.SendTeam(context.Background(), "t-flaky", "", "Also cover the retry path"); err != nil {
		t.Fatal(err)
	}
	if fl = sampleSummary(t, m, "t-flaky"); fl.Accepted {
		t.Fatal("still accepted after new work")
	}

	if d := sampleSummary(t, m, "t-docs"); d.Phase != PhaseFinished {
		t.Fatalf("stopped task phase %q", d.Phase)
	}
	if ci := sampleSummary(t, m, "t-ci"); ci.Phase != PhaseWorking {
		t.Fatalf("queued task phase %q", ci.Phase)
	}
}

// State spans come from the status history: working, waiting for the
// person, idle, nothing while stopped; joined, clipped to the range.
func TestStateSpans(t *testing.T) {
	t0 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	a := Agent{Status: StatusRunning, Step: "Run go test ./...", History: []StatusMark{
		{at(0), StatusStarting}, {at(1), StatusRunning}, {at(10), StatusWaiting}, {at(15), StatusRunning},
		{at(30), StatusIdle}, {at(40), StatusStopped}, {at(50), StatusRunning},
	}}
	got := StateSpans(a, at(5), at(60))
	want := []struct {
		st         string
		start, end int
	}{{StateWorking, 5, 10}, {StateWaiting, 10, 15}, {StateWorking, 15, 30}, {StateIdle, 30, 40}, {StateAsleep, 40, 50}, {StateWorking, 50, 60}}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if got[i].State != w.st || !got[i].Start.Equal(at(w.start)) || !got[i].End.Equal(at(w.end)) {
			t.Fatalf("span %d: %+v, want %+v", i, got[i], w)
		}
	}
	if got[len(got)-1].Label != "Run go test ./..." {
		t.Fatalf("current span's label %q", got[len(got)-1].Label)
	}
}

func TestTimelineEventsSample(t *testing.T) {
	m := NewMock(false)
	defer m.Close()
	w, _ := m.Workspace(context.Background())
	kinds := map[string]int{}
	for _, e := range TimelineEvents(w, time.Now().Add(-4*time.Hour)) {
		kinds[e.Kind]++
	}
	if kinds[EventDelegated] < 3 || kinds[EventDone] < 2 || kinds[EventMerged] != 1 {
		t.Fatalf("%v", kinds)
	}
}
