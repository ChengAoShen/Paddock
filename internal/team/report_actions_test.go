package team

import (
	"strings"
	"testing"

	"paddock/internal/store"
)

// Reports only from the lead (0.0.23): a teammate's report goes to whoever
// gave it the task, not to the person's report page and not to the
// person's unread messages (no notification), a stuck one included. The
// lead's report is on the page. A 0.0.22 App's send-back still gives the
// person's words to the agent.
func TestReportsOnlyFromLead(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Reports", Dir: repo, Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &team)
	lead := team.Lead
	e.idle(t, lead, 0)
	t1, w := taskIDOf(t, e.call(t, lead, "delegate", map[string]any{"task": "first job", "agent": "fake", "name": "Worker", "keep": true}))
	e.idle(t, w, 1)
	if r := e.call(t, w, "report", map[string]any{"status": "stuck", "summary": "need a key"}); r.IsError || !strings.Contains(r.Joined(), "to ") {
		t.Fatal(r.Joined())
	}
	var list struct{ Reports []Report }
	e.get(t, "/v1/reports?all=1", &list)
	for _, r := range list.Reports {
		if r.Session == w {
			t.Fatalf("a teammate's report on the person's page: %+v", r)
		}
	}
	unread, _ := e.h.db.Inbox(store.ToHuman, true)
	for _, m := range unread {
		if m.From == w {
			t.Fatalf("a teammate's report unread for the person: %+v", m)
		}
	}
	for _, it := range e.h.Attention() {
		if it.Kind == AttentionMessage && it.SessionID == w {
			t.Fatalf("a teammate's report in Needs-you: %+v", it)
		}
	}
	got := false
	in, _ := e.h.db.Inbox(lead, false)
	for _, m := range in {
		got = got || m.From == w && m.Kind == "report"
	}
	if !got {
		t.Fatal("the lead did not get its teammate's report")
	}

	if r := e.call(t, lead, "report", map[string]any{"status": "done", "summary": "all done"}); r.IsError {
		t.Fatal(r.Joined())
	}
	list.Reports = nil
	e.get(t, "/v1/reports", &list)
	if len(list.Reports) != 1 || list.Reports[0].Session != lead || list.Reports[0].Status != "done" {
		t.Fatalf("the person's reports: %+v", list.Reports)
	}

	// A 0.0.22 App's send-back on the teammate's task (asked by session).
	if err := e.h.SendBackReport(t1, " "); err == nil {
		t.Fatal("a send-back with no comment")
	}
	e.post(t, "/v1/reports/"+t1+"/send-back", map[string]string{"comment": "use the test key"}, nil)
	msgs, _ := e.h.db.Inbox(w, false)
	found := false
	for _, m := range msgs {
		found = found || m.From == store.ToHuman && m.Kind == "task" && strings.Contains(m.Text, "use the test key") && strings.Contains(m.Text, t1)
	}
	if !found {
		t.Fatalf("the worker did not get the answer: %+v", msgs)
	}
	list.Reports = nil
	e.get(t, "/v1/reports?session="+w, &list)
	if len(list.Reports) == 0 || list.Reports[0].ID != t1 || list.Reports[0].State != ReportSentBack {
		t.Fatalf("sent back: %+v", list.Reports)
	}
}
