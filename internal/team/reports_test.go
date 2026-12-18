package team

import (
	"encoding/json"
	"strings"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

func taskIDOf(t *testing.T, r mcpbus.Result) (id, session string) {
	t.Helper()
	if r.IsError {
		t.Fatal(r.Joined())
	}
	var v struct {
		TaskID  string `json:"task_id"`
		Session string `json:"session"`
	}
	if err := json.Unmarshal([]byte(r.Joined()), &v); err != nil || v.TaskID == "" {
		t.Fatalf("no task id: %s", r.Joined())
	}
	return v.TaskID, v.Session
}

// Every task given with delegate has an id; a report carries it back. A
// late report on an earlier task is kept on that task but closes nothing
// else; with two tasks open a report must say which. The report page
// reads the tasks with their summaries, files and deliverables.
func TestTaskIDsAndReports(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Reports", Dir: repo, Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &team)
	lead := team.Lead
	e.idle(t, lead, 0)

	t1, w := taskIDOf(t, e.call(t, lead, "delegate", map[string]any{"task": "first job", "agent": "fake", "name": "Worker", "keep": true}))
	e.idle(t, w, 1)
	if !strings.Contains(e.said(w)+promptsOf(e, w), t1) {
		t.Errorf("the worker's brief does not carry %s", t1)
	}
	t2, _ := taskIDOf(t, e.call(t, lead, "delegate", map[string]any{"to": "Worker", "task": "second job"}))
	if t1 == t2 {
		t.Fatalf("one id for two tasks: %s", t1)
	}

	// two open tasks: the report must say which
	if r := e.call(t, w, "report", map[string]any{"status": "done", "summary": "x"}); !r.IsError || !strings.Contains(r.Joined(), t2) {
		t.Fatalf("no task id with two open: %s", r.Joined())
	}
	// a late report on the first task closes it, not the second
	r := e.call(t, w, "report", map[string]any{"task_id": t1, "status": "done", "summary": "one\ntwo\nthree\nfour",
		"files": []string{"a.go"}, "deliverables": []string{"https://example.com/x"}})
	if r.IsError || !strings.Contains(r.Joined(), "earlier task") {
		t.Fatalf("late report: %s", r.Joined())
	}
	if x := e.row(t, w); x.ReportStatus == "done" {
		t.Fatal("a late report on an earlier task marked the agent done")
	}
	if open, _ := e.h.db.Delegations(store.DelegationQuery{Session: w, Open: true}); len(open) != 1 || TaskRef(open[0].ID) != t2 {
		t.Fatalf("open after the late report: %+v", open)
	}
	// someone else's task
	if r := e.call(t, lead, "report", map[string]any{"task_id": t2, "status": "done", "summary": "mine"}); !r.IsError {
		t.Fatalf("reported on another agent's task: %s", r.Joined())
	}
	// stuck is blocked; the one open task needs no id
	if r := e.call(t, w, "report", map[string]any{"status": "stuck", "summary": "need the API key"}); r.IsError {
		t.Fatal(r.Joined())
	}
	if x := e.row(t, w); x.ReportStatus != "blocked" {
		t.Fatalf("stuck: status %q", x.ReportStatus)
	}
	msgs, _ := e.h.db.Inbox(lead, false)
	got := ""
	for _, m := range msgs {
		got += m.Text + "\n"
	}
	if !strings.Contains(got, "(task "+t2+")") || !strings.Contains(got, "(task "+t1+", an earlier one") {
		t.Errorf("the lead read %q", got)
	}

	var list struct{ Reports []Report }
	e.get(t, "/v1/reports", &list) // a teammate's reports are its lead's, not the person's
	if len(list.Reports) != 0 {
		t.Fatalf("the person's reports: %+v", list.Reports)
	}
	e.get(t, "/v1/reports?session="+w, &list)
	if len(list.Reports) != 2 || list.Reports[0].ID != t2 || list.Reports[1].ID != t1 {
		t.Fatalf("reports: %+v", list.Reports)
	}
	one := list.Reports[1]
	if one.Status != "done" || len(one.Lines) != 3 || one.Lines[2] != "three" || !strings.Contains(one.Summary, "four") ||
		one.By != lead || one.Task != "first job" || !strings.HasPrefix(one.Name, "Worker") || one.Reported.IsZero() {
		t.Errorf("report %+v", one)
	}
	if len(one.Files) != 1 || one.Files[0].Path != "a.go" || len(one.Deliverables) != 1 || one.Deliverables[0].URL != "https://example.com/x" {
		t.Errorf("files %+v deliverables %+v", one.Files, one.Deliverables)
	}
	if list.Reports[0].Status != "blocked" || !strings.HasPrefix(list.Reports[0].Task, "second job") {
		t.Errorf("second %+v", list.Reports[0])
	}
	var byID Report
	e.get(t, "/v1/reports/"+t1, &byID)
	if byID.ID != t1 || byID.Status != "done" {
		t.Errorf("GET one: %+v", byID)
	}
}

// An agent on its own has delegate and send_message, and its first
// delegation makes it a team's lead; the task has an id.
func TestSoloDelegates(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	meta, err := e.m.Create(t.Context(), agentd.CreateRequest{Agent: "fake", Dir: repo})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	e.h.EnsureRow(meta.ID)
	names := map[string]bool{}
	for _, x := range mcpbus.ToolsOf(mcpbus.SetSolo, true) {
		names[x.Name] = true
	}
	if !names["delegate"] || !names["send_message"] || !names["team"] || names["report"] || names["list_agents"] {
		t.Fatalf("solo tools %v", names)
	}
	if got := e.call(t, meta.ID, mcpbus.ToolsetCall, nil).Joined(); got != mcpbus.SetSolo {
		t.Fatalf("alone: %s", got)
	}
	id, _ := taskIDOf(t, e.call(t, meta.ID, "delegate", map[string]any{"task": "look around", "agent": "fake"}))
	me := e.row(t, meta.ID)
	if me.Team == "" || me.Role != "lead" {
		t.Fatalf("after delegating: %+v", me)
	}
	if got := e.call(t, meta.ID, mcpbus.ToolsetCall, nil).Joined(); got != mcpbus.SetSolo {
		t.Errorf("after delegating, the tools changed: %s", got) // it keeps its tools; team runs the rest
	}
	if !strings.HasPrefix(id, "t") {
		t.Errorf("task id %q", id)
	}
}

// promptsOf is the text of a session's prompts.
func promptsOf(e *env, id string) string {
	var b strings.Builder
	for _, ev := range e.h.ReadLog(id) {
		if ev.Kind == agentd.EventPrompt {
			b.Write(ev.Data)
		}
	}
	return b.String()
}
