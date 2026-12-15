package client

import (
	"testing"
	"time"
)

var allKinds = NotifyKinds{Approvals: true, Done: true, Errors: true, Quota: true, Mentions: true}

func noticeKinds(ns []Notice) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Kind+":"+n.SessionID)
	}
	return out
}

func notifyFixture() *Workspace {
	return &Workspace{
		Tasks: []Task{{ID: "t1", Title: "Task one", Lead: "lead"}},
		Agents: []Agent{
			{ID: "lead", TaskID: "t1", Name: "Lead", Role: RoleLead, Status: StatusRunning},
			{ID: "worker", TaskID: "t1", Name: "Worker", Role: RoleWorker, ParentID: "lead", Status: StatusRunning},
			{ID: "sub", TaskID: "t1", Name: "Explore", Role: RoleSubagent, ParentID: "lead", Status: StatusRunning},
		},
		Accounts: []Account{{ID: "claude/max", Label: "Claude Max", Windows: []QuotaWindow{{Kind: "5h", UsedPercent: 60}, {Kind: "balance", Balance: 1}}}},
	}
}

func cloneWS(w *Workspace) *Workspace {
	c := *w
	c.Agents = append([]Agent(nil), w.Agents...)
	c.Accounts = append([]Account(nil), w.Accounts...)
	for i := range c.Accounts {
		c.Accounts[i].Windows = append([]QuotaWindow(nil), c.Accounts[i].Windows...)
	}
	return &c
}

func TestNoticesTurnsAndErrors(t *testing.T) {
	prev := notifyFixture()
	next := cloneWS(prev)
	next.Agents[0].Status = StatusIdle  // the lead's turn ended
	next.Agents[1].Status = StatusIdle  // a worker's: its lead answers for it
	next.Agents[2].Status = StatusError // a sub-agent's problem is its parent's
	got := Notices(prev, next, allKinds, "", nil)
	if len(got) != 1 || got[0].Kind != NoticeDone || got[0].SessionID != "lead" || got[0].Title != "Task one" {
		t.Fatalf("a lead finishing notifies, a worker or sub-agent does not: %+v", got)
	}
	// The same workspace again is no event.
	if got := Notices(next, cloneWS(next), allKinds, "", nil); len(got) != 0 {
		t.Fatalf("one notification per event: %+v", got)
	}
	// An error, from a worker too: a new item of the Hub's queue.
	e := cloneWS(next)
	e.Agents[1].Status = StatusError
	e.Attention = []AttentionItem{{ID: "blocked:worker", Kind: AttentionBlocked, SubKind: "error", SessionID: "worker", Agent: "Worker", Title: "Task one", Detail: "limit"}}
	if got := Notices(next, e, allKinds, "", nil); len(got) != 1 || got[0].Kind != NoticeErrors || got[0].SessionID != "worker" || got[0].Detail != "limit" {
		t.Fatalf("%+v", got)
	}
	// Still in the queue: not again.
	if got := Notices(e, cloneWS(e), allKinds, "", nil); len(got) != 0 {
		t.Fatalf("once per item: %+v", got)
	}
	// Running to waiting is no finish; a new agent is no transition.
	w := cloneWS(prev)
	w.Agents[0].Status = StatusWaiting
	w.Agents = append(w.Agents, Agent{ID: "new", Role: RoleLead, Status: StatusError})
	if got := Notices(prev, w, allKinds, "", nil); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	// No baseline, no notification.
	if got := Notices(nil, next, allKinds, "", nil); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestNoticesSettingsAndViewing(t *testing.T) {
	prev := notifyFixture()
	next := cloneWS(prev)
	next.Agents[0].Status = StatusDone
	if got := Notices(prev, next, NotifyKinds{Approvals: true, Errors: true, Quota: true, Mentions: true}, "", nil); len(got) != 0 {
		t.Fatalf("done is off: %+v", got)
	}
	if got := Notices(prev, next, allKinds, "lead", nil); len(got) != 0 {
		t.Fatalf("not for the session being looked at: %+v", got)
	}
	if got := Notices(prev, next, allKinds, "worker", nil); len(got) != 1 {
		t.Fatalf("another session being looked at does not matter: %+v", got)
	}
}

func TestNoticesQuotaOncePerWindow(t *testing.T) {
	sent := map[string]bool{}
	prev := notifyFixture()
	hot := cloneWS(prev)
	hot.Accounts[0].Windows[0].UsedPercent = 91
	got := Notices(prev, hot, allKinds, "", sent)
	if len(got) != 1 || got[0].Kind != NoticeQuota || got[0].Title != "Claude Max" || got[0].Detail != "5h" || got[0].SessionID != "" {
		t.Fatalf("%+v", got)
	}
	// Still over: not again, whatever else moves.
	hotter := cloneWS(hot)
	hotter.Accounts[0].Windows[0].UsedPercent = 97
	hotter.Accounts[0].Windows[0].ResetAt = time.Now().Add(time.Hour)
	if got := Notices(hot, hotter, allKinds, "", sent); len(got) != 0 {
		t.Fatalf("once per window: %+v", got)
	}
	// The window resets, and fills again: told again.
	if got := Notices(hotter, prev, allKinds, "", sent); len(got) != 0 || len(sent) != 0 {
		t.Fatalf("%+v %v", got, sent)
	}
	if got := Notices(prev, hot, allKinds, "", sent); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	// Opening the app with a window already over notifies nothing.
	if got := Notices(nil, hot, allKinds, "", map[string]bool{}); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	// A balance has no percent.
	bal := cloneWS(prev)
	bal.Accounts[0].Windows[1].UsedPercent = 100
	if got := Notices(prev, bal, allKinds, "", map[string]bool{}); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestNoticesApprovalsAndMessages(t *testing.T) {
	prev := notifyFixture()
	prev.Attention = []AttentionItem{
		{ID: "approval:a1", Kind: AttentionApproval, SessionID: "lead", Agent: "Lead", Title: "Old"},
		{ID: "message:1", Kind: AttentionMessage, SessionID: "lead", Agent: "Lead", Detail: "old"},
	}
	next := cloneWS(prev)
	next.Attention = append(append([]AttentionItem(nil), prev.Attention...),
		AttentionItem{ID: "approval:a2", Kind: AttentionApproval, SessionID: "worker", Agent: "Worker", Title: "Run it"},
		AttentionItem{ID: "message:2", Kind: AttentionMessage, SessionID: "lead", Agent: "Lead", Detail: "need you"},
		AttentionItem{ID: "review:team:t1", Kind: AttentionReview, SessionID: "lead"},
		AttentionItem{ID: "deadline:e1", Kind: AttentionDeadlineRisk})
	got := Notices(prev, next, allKinds, "", nil)
	kinds := noticeKinds(got)
	want := []string{"approvals:worker", "mentions:lead"}
	if len(kinds) != 2 || kinds[0] != want[0] || kinds[1] != want[1] {
		t.Fatalf("got %v, want %v", kinds, want)
	}
	if got[0].Title != "Worker" || got[0].Detail != "Run it" || got[1].Detail != "need you" {
		t.Fatalf("texts: %+v", got)
	}
	if got := Notices(prev, next, NotifyKinds{}, "", nil); len(got) != 0 {
		t.Fatalf("all off: %+v", got)
	}
	// The session being looked at is never told.
	if got := Notices(prev, next, allKinds, "worker", nil); len(got) != 1 || got[0].Kind != NoticeMentions {
		t.Fatalf("viewing: %+v", got)
	}
}
