package team

import (
	"strings"
	"testing"

	"paddock/internal/store"
)

// Accept takes a done report; send back gives the task back to its agent
// as a task message with the comment, opens the task again, and a new
// report on it is one to read anew.
func TestReportAcceptSendBack(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Reports", Dir: repo, Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &team)
	lead := team.Lead
	e.idle(t, lead, 0)
	t1, w := taskIDOf(t, e.call(t, lead, "delegate", map[string]any{"task": "first job", "agent": "fake", "name": "Worker", "keep": true}))
	e.idle(t, w, 1)
	if r := e.call(t, w, "report", map[string]any{"status": "stuck", "summary": "need a key"}); r.IsError {
		t.Fatal(r.Joined())
	}
	if err := e.h.AcceptReport(t1); err == nil {
		t.Fatal("a blocked report was accepted")
	}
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
	var list struct{ Reports []Report }
	e.get(t, "/v1/reports", &list)
	if r := list.Reports[0]; r.ID != t1 || r.State != ReportSentBack || r.Comment != "use the test key" || !r.Latest {
		t.Fatalf("sent back: %+v", r)
	}
	if r := e.call(t, w, "report", map[string]any{"task_id": t1, "status": "done", "summary": "done with the key"}); r.IsError {
		t.Fatal(r.Joined())
	}
	list.Reports = nil // a decode into the old slice keeps what is left out
	e.get(t, "/v1/reports", &list)
	if r := list.Reports[0]; r.State != "" || r.Status != "done" {
		t.Fatalf("reported again: %+v", r)
	}
	e.post(t, "/v1/reports/"+t1+"/accept", nil, nil)
	e.get(t, "/v1/reports", &list)
	if r := list.Reports[0]; r.State != ReportAccepted {
		t.Fatalf("accepted: %+v", r)
	}
}
