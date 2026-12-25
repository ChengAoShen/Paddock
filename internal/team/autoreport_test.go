package team

import (
	"strings"
	"testing"
	"time"

	"paddock/internal/store"
)

func TestFinalText(t *testing.T) {
	text := func(s string) store.Block { return store.Block{Type: "text", Text: s} }
	tool := store.Block{Type: "tool_use", Name: "Bash"}
	long := "Findings:\n- one\n- two\n- three"
	for name, c := range map[string]struct {
		blocks []store.Block
		want   string
		worked bool
	}{
		"nothing":            {nil, "", false},
		"an answer":          {[]store.Block{text("It is 4.")}, "It is 4.", false},
		"the last text":      {[]store.Block{text("Let me look."), tool, text("Fixed the login.")}, "Fixed the login.", true},
		"the report above":   {[]store.Block{text(long), tool, text("The report is above.")}, long + "\n\nThe report is above.", true},
		"a late result":      {[]store.Block{{Type: "tool_use"}, text("OK")}, "OK", false},
		"a brief is no work": {[]store.Block{text("It is 4."), {Type: "tool_use", Name: "mcp__paddock__brief"}}, "It is 4.", false},
		"ends in a tool use": {[]store.Block{text("Looking."), tool}, "Looking.", true},
	} {
		if got, worked := finalText(&store.Message{Content: c.blocks}); got != c.want || worked != c.worked {
			t.Errorf("%s: %q %v", name, got, worked)
		}
	}
}

// A lead that worked and stopped has its reply as its report, "replied",
// one a conversation; a plain answer makes none, a teammate's none for the
// person, and a report the agent makes itself takes its place.
func TestReplyKeptAsReport(t *testing.T) {
	e := newEnv(t)
	var tm TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Auto", Dir: gitRepo(t), Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &tm)
	lead := tm.Lead
	e.idle(t, lead, 0)
	reports := func() []Report {
		var out struct{ Reports []Report }
		e.get(t, "/v1/reports", &out)
		return out.Reports
	}
	turn := func(id string, worked bool, s string) *store.Message {
		m := &store.Message{Session: id, Role: "assistant", Created: time.Now().UTC()}
		if worked {
			m.Content = append(m.Content, store.Block{Type: "tool_use", Name: "Bash"})
		}
		m.Content = append(m.Content, store.Block{Type: "text", Text: s})
		return m
	}
	e.h.autoReportOf(lead, "fix it", turn(lead, false, "It is 4."), "end_turn")
	e.h.autoReportOf(lead, "fix it", turn(lead, true, "half"), "cancelled")
	if rs := reports(); len(rs) != 0 {
		t.Fatalf("an answer or a cancelled turn made a report: %+v", rs)
	}
	e.h.autoReportOf(lead, "fix it", turn(lead, true, "Fixed the login."), "end_turn")
	e.h.autoReportOf(lead, "fix it", turn(lead, true, "And the logout."), "end_turn")
	rs := reports()
	if len(rs) != 1 || rs[0].Status != StatusReplied || rs[0].Summary != "And the logout." || rs[0].Session != lead {
		t.Fatalf("reports %+v", rs)
	}
	if rs[0].Asked != "fix it" || rs[0].Brief != nil {
		t.Fatalf("asked %q, brief %+v", rs[0].Asked, rs[0].Brief)
	}
	// The agent's own four lines go with the turn they were written in.
	if r := e.call(t, lead, "brief", map[string]any{"asked": "Fix the sign-out"}); !r.IsError {
		t.Error("a brief with no result was taken")
	}
	during := turn(lead, true, "Signing out works.")
	if r := e.call(t, lead, "brief", map[string]any{"asked": "Fix the\nsign-out", "result": "**It** works", "how": "One line", "next": "None."}); r.IsError {
		t.Fatal(r.Joined())
	}
	e.h.autoReportOf(lead, "fix it", during, "end_turn")
	if b := reports()[0].Brief; b == nil || b.Asked != "Fix the sign-out" || b.Result != "It works" || b.How != "One line" || b.Next != "" {
		t.Fatalf("brief %+v", b)
	}
	e.h.autoReportOf(lead, "and now?", turn(lead, true, "And the logout."), "end_turn")
	if b := reports()[0].Brief; b != nil {
		t.Fatalf("an earlier turn's brief shows on the next: %+v", b)
	}
	if n := len(e.h.taskOf(lead)); n != 0 {
		t.Fatal("it opened a task")
	}
	_, w := taskIDOf(t, e.call(t, lead, "delegate", map[string]any{"task": "job", "agent": "fake", "name": "Worker", "keep": true}))
	e.idle(t, w, 1)
	e.h.autoReportOf(w, "fix it", turn(w, true, "Worker's own."), "end_turn")
	for _, r := range reports() {
		if r.Session == w {
			t.Fatalf("a teammate's reply came to the person: %+v", r)
		}
	}
	if r := e.call(t, lead, "report", map[string]any{"status": "done", "summary": "All in."}); r.IsError {
		t.Fatal(r.Joined())
	}
	rs = reports()
	if len(rs) != 1 || rs[0].Status != "done" || !strings.Contains(rs[0].Summary, "All in.") {
		t.Fatalf("its own report did not take the place: %+v", rs)
	}
}
