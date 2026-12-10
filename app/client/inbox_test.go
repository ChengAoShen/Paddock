package client

import (
	"testing"
	"time"
)

func inboxByID(items []InboxItem) map[string]InboxItem {
	m := map[string]InboxItem{}
	for _, i := range items {
		m[i.SessionID] = i
	}
	return m
}

// The sample workspace has every reason: an approval, a question, an
// error, a message and a finish.
func TestInboxSampleHasEveryReason(t *testing.T) {
	m := NewMock(true)
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	items := Inbox(w, InboxMarks{}, time.Now())
	got := map[InboxReason]bool{}
	for _, i := range items {
		got[i.Reason] = true
	}
	for _, r := range []InboxReason{InboxApproval, InboxQuestion, InboxError, InboxMessage, InboxFinished} {
		if !got[r] {
			t.Errorf("no %s item in the sample inbox: %+v", r, items)
		}
	}
	for i := 1; i < len(items); i++ {
		if rank(items[i-1]) > rank(items[i]) {
			t.Errorf("urgent items come first: %+v", items)
		}
	}
	for _, i := range items {
		if i.SessionID == "a-tests" || i.SessionID == "a-explore" {
			t.Errorf("a sub-agent is not in the inbox: %+v", i)
		}
	}
}

func inboxFixture(now time.Time) *Workspace {
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	return &Workspace{
		Tasks: []Task{{ID: "t1", Title: "Task one", Lead: "lead"}, {ID: "t2", Title: "Solo", Lead: "solo"}},
		Agents: []Agent{
			{ID: "lead", TaskID: "t1", Name: "Lead", Role: RoleLead, Status: StatusIdle, Turns: 2, Updated: ago(time.Hour), Activity: "Done"},
			{ID: "worker", TaskID: "t1", Name: "Worker", Role: RoleWorker, ParentID: "lead", Status: StatusIdle, Turns: 2, Updated: ago(time.Hour)},
			{ID: "fe", TaskID: "t1", Name: "Frontend", Role: "frontend", ParentID: "worker", Status: StatusIdle, Turns: 2, Updated: ago(time.Hour)},
			{ID: "sub", TaskID: "t1", ParentID: "lead", Name: "Explore", Role: RoleSubagent, Status: StatusError, Updated: ago(time.Hour)},
			{ID: "solo", TaskID: "t2", Name: "Solo", Role: RoleLead, Status: StatusRunning, Turns: 1, Updated: ago(time.Minute)},
			{ID: "old", TaskID: "t2", Name: "Old", Role: RoleLead, Status: StatusDone, Turns: 1, Updated: ago(10 * 24 * time.Hour)},
		},
	}
}

func TestInboxDerivation(t *testing.T) {
	now := time.Now()
	w := inboxFixture(now)
	got := inboxByID(Inbox(w, InboxMarks{}, now))
	if len(got) != 1 || got["lead"].Reason != InboxFinished {
		t.Fatalf("only the lead's finish counts (not a worker's, a sub-agent's, a running or an old one): %+v", got)
	}

	// An approval outranks the finish, and a question the approval.
	w.Approvals = []Approval{{ID: "a1", SessionID: "lead", Kind: "execute", Title: "Run it", Created: now}}
	if i := inboxByID(Inbox(w, InboxMarks{}, now))["lead"]; i.Reason != InboxApproval || i.Count != 1 || i.Detail != "Run it" {
		t.Fatalf("approval: %+v", i)
	}
	w.Approvals = append(w.Approvals, Approval{ID: "a2", SessionID: "lead", Kind: "question", Title: "Which one?", Created: now.Add(-time.Minute)})
	if i := inboxByID(Inbox(w, InboxMarks{}, now))["lead"]; i.Reason != InboxQuestion || i.Count != 2 || !i.Time.Equal(now) {
		t.Fatalf("question: %+v", i)
	}

	// An error, and a message to the person.
	w.Approvals = nil
	w.Agents[1].Status = StatusError
	w.Agents[1].Activity = "boom"
	w.Messages = []TeamMessage{{ID: "m1", From: "solo", To: "you", Text: "Hello", Time: now}, {ID: "m2", From: "lead", To: "worker", Text: "x", Time: now}}
	got = inboxByID(Inbox(w, InboxMarks{}, now))
	if got["worker"].Reason != InboxError || got["worker"].Detail != "boom" || got["solo"].Reason != InboxMessage || got["lead"].Reason != InboxFinished {
		t.Fatalf("%+v", got)
	}
	if items := Inbox(w, InboxMarks{}, now); items[0].Reason != InboxError || items[len(items)-1].Reason == InboxError {
		t.Fatalf("errors before the rest: %+v", items)
	}
}

// A member the person added under the lead is theirs: its finish counts.
func TestInboxMemberThePersonStarted(t *testing.T) {
	now := time.Now()
	w := inboxFixture(now)
	w.Agents = append(w.Agents, Agent{ID: "mine", TaskID: "t1", Name: "Mine", Role: RoleWorker, ParentID: "lead", DelegatedBy: "you", Status: StatusIdle, Turns: 2, Updated: now.Add(-time.Hour)})
	got := inboxByID(Inbox(w, InboxMarks{}, now))
	if got["mine"].Reason != InboxFinished || got["fe"].Reason != "" || got["worker"].Reason != "" {
		t.Fatalf("%+v", got)
	}
}

func TestInboxMarks(t *testing.T) {
	now := time.Now()
	w := inboxFixture(now)
	var m InboxMarks
	first := Inbox(w, m, now)[0]

	// Read hides it ...
	m.MarkRead(first)
	if got := Inbox(w, m, now); len(got) != 0 {
		t.Fatalf("read item still there: %+v", got)
	}
	// ... until a later event of the session: it finishes another turn.
	w.Agents[0].Updated = now.Add(time.Minute)
	if got := Inbox(w, m, now.Add(2*time.Minute)); len(got) != 1 {
		t.Fatalf("a new event brings it back: %+v", got)
	}

	// Snoozed hides it until new activity, or another status.
	m = InboxMarks{}
	it := Inbox(w, m, now)[0]
	m.Snooze(it)
	if got := Inbox(w, m, now); len(got) != 0 {
		t.Fatalf("snoozed item still there: %+v", got)
	}
	w.Agents[0].Status = StatusDone
	if got := Inbox(w, m, now); len(got) != 1 {
		t.Fatalf("a changed state brings it back: %+v", got)
	}
	w.Agents[0].Status = StatusIdle
	w.Agents[0].Updated = now.Add(time.Hour)
	if got := Inbox(w, m, now.Add(2*time.Hour)); len(got) != 1 {
		t.Fatalf("new activity brings it back: %+v", got)
	}

	// Opening the session answers a finish, not a request.
	m = InboxMarks{}
	m.Open("lead", now)
	if got := Inbox(w, m, now.Add(2*time.Hour)); len(got) != 1 {
		t.Fatalf("a finish after the opening is unread: %+v", got)
	}
	w.Agents[0].Updated = now.Add(-time.Minute)
	if got := Inbox(w, m, now); len(got) != 0 {
		t.Fatalf("a finish before the opening is read: %+v", got)
	}
	w.Approvals = []Approval{{ID: "a1", SessionID: "lead", Title: "Run it", Created: now.Add(-time.Minute)}}
	if got := Inbox(w, m, now); len(got) != 1 || got[0].Reason != InboxApproval {
		t.Fatalf("opening does not answer an approval: %+v", got)
	}
}

func TestInboxPrune(t *testing.T) {
	now := time.Now()
	w := inboxFixture(now)
	m := InboxMarks{Read: map[string]int64{"lead": 1, "gone": 1}, Snoozed: map[string]Snooze{"gone": {}}, Opened: map[string]int64{"lead": now.UnixMilli(), "gone": 1}}
	m.Prune(w, now)
	if len(m.Read) != 1 || len(m.Snoozed) != 0 || len(m.Opened) != 1 {
		t.Fatalf("%+v", m)
	}
}
