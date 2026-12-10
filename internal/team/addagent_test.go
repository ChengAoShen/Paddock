package team

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// A single agent may start with no prompt: it is idle, nothing is sent to
// the program, its session has no title (the first message names it) and
// its task is called after the project. Every other team needs the task.
func TestCreateTeamAloneWithoutPrompt(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Dir: dir, Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	if ts.Lead == "" || len(ts.Members) != 1 || ts.Template != TemplateSingle {
		t.Fatalf("team %+v", ts)
	}
	if ts.TaskInfo == nil || ts.TaskInfo.Title != filepath.Base(dir) {
		t.Fatalf("task %+v, want titled by the project %q", ts.TaskInfo, filepath.Base(dir))
	}
	waitFor(t, "the lead ready", 30*time.Second, func() bool {
		m, err := e.m.Session(ts.Lead)
		return err == nil && m.Status == agentd.StatusIdle
	})
	time.Sleep(300 * time.Millisecond) // then: nothing is sent
	meta, err := e.m.Session(ts.Lead)
	if err != nil || meta.Turns != 0 || meta.Status != agentd.StatusIdle || meta.Title != "" {
		t.Fatalf("lead %+v %v", meta, err)
	}
	for _, ev := range e.h.readLog(ts.Lead) {
		if ev.Kind == agentd.EventTurnEnd {
			t.Fatalf("the agent was sent something: %+v", ev)
		}
	}
	// The first message names the session.
	if err := e.m.Prompt(context.Background(), ts.Lead, agentd.PromptRequest{Text: acptest.Script(acptest.Step{Say: "hi"})}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 1)
	if meta, _ := e.m.Session(ts.Lead); meta.Title == "" {
		t.Fatalf("no title after the first message: %+v", meta)
	}

	// A lead + workers opens idle too: its lead is sent nothing.
	lt, err := e.h.CreateTeam(context.Background(), CreateTeamRequest{Dir: dir, Template: TemplateLead, Lead: MemberSpec{Agent: "fake"}, Workers: []MemberSpec{{Agent: "fake2"}}})
	if err != nil {
		t.Fatalf("lead + workers with no prompt: %v", err)
	}
	waitFor(t, "the idle lead ready", 30*time.Second, func() bool {
		m, err := e.m.Session(lt.Lead)
		return err == nil && m.Status == agentd.StatusIdle
	})
	time.Sleep(300 * time.Millisecond)
	if m, _ := e.m.Session(lt.Lead); m.Turns != 0 {
		t.Fatalf("the idle lead was sent something: %+v", m)
	}
	for _, req := range []CreateTeamRequest{
		{Dir: dir, Template: TemplateVersions, Lead: MemberSpec{Agent: "fake"}, Workers: []MemberSpec{{Agent: "fake"}, {Agent: "fake2"}}},
		{Dir: dir, Lead: MemberSpec{Agent: "fake"}, Workers: []MemberSpec{{Agent: "fake2"}}},
	} {
		if _, err := e.h.CreateTeam(context.Background(), req); err == nil {
			t.Fatalf("%s with no prompt started", req.Template)
		}
	}
}

// The person adds an agent to a conversation in no team: it becomes the
// lead of one, the new agent is its teammate; added from the teammate, it
// still joins the lead's team, under the lead.
func TestDelegateFromConversation(t *testing.T) {
	e := newEnv(t)
	meta, err := e.m.Create(context.Background(), agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	var out struct {
		Session string `json:"session"`
		Started string `json:"started"`
	}
	e.post(t, "/v1/sessions/"+meta.ID+"/delegate", DelegateRequest{Task: acptest.Script(acptest.Step{Say: "on it"}), Agent: "fake2", Name: "Reviewer"}, &out)
	if out.Session == "" || out.Started != "Reviewer" {
		t.Fatalf("delegate: %+v", out)
	}
	lead, err := e.h.db.Session(meta.ID)
	if err != nil || lead.Team == "" || lead.Role != "lead" {
		t.Fatalf("lead %+v %v", lead, err)
	}
	var ts TeamStatus
	e.get(t, "/v1/teams/"+lead.Team, &ts)
	if len(ts.Members) != 2 || ts.Lead != meta.ID {
		t.Fatalf("team %+v", ts)
	}
	w, _ := e.h.db.Session(out.Session)
	if w.Team != lead.Team || w.Parent != meta.ID || w.DelegatedBy != store.ToHuman || w.NameSource != store.NameUser {
		t.Fatalf("worker %+v", w)
	}
	e.post(t, "/v1/sessions/"+out.Session+"/delegate", DelegateRequest{Task: acptest.Script(acptest.Step{Say: "me too"}), Agent: "fake"}, &out)
	w2, _ := e.h.db.Session(out.Session)
	if w2.Team != lead.Team || w2.Parent != meta.ID {
		t.Fatalf("second worker %+v", w2)
	}
}

// Added with a parent, the new agent works under that member of the team
// (not the lead); a sub-agent, history or another team's agent is refused.
func TestDelegateUnderParent(t *testing.T) {
	e := newEnv(t)
	meta, err := e.m.Create(context.Background(), agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	var out struct {
		Session string `json:"session"`
	}
	e.post(t, "/v1/sessions/"+meta.ID+"/delegate", DelegateRequest{Task: acptest.Script(acptest.Step{Say: "on it"}), Agent: "fake2", Name: "Backend"}, &out)
	backend := out.Session
	e.post(t, "/v1/sessions/"+backend+"/delegate", DelegateRequest{Task: acptest.Script(acptest.Step{Say: "tests"}), Agent: "fake", Parent: backend}, &out)
	w, _ := e.h.db.Session(out.Session)
	lead, _ := e.h.db.Session(meta.ID)
	if w.Team != lead.Team || w.Parent != backend {
		t.Fatalf("under backend: %+v", w)
	}
	// Invoked on the lead, a parent names where it goes.
	e.post(t, "/v1/sessions/"+meta.ID+"/delegate", DelegateRequest{Task: acptest.Script(acptest.Step{Say: "more"}), Agent: "fake", Parent: backend}, &out)
	if w, _ := e.h.db.Session(out.Session); w.Parent != backend {
		t.Fatalf("from the lead, under backend: %+v", w)
	}
	// Refused: a sub-agent, history, an agent of no such team.
	e.h.db.PutSession(store.Session{ID: backend + ":tc1", Team: lead.Team, Parent: backend, Kind: store.KindSubagent, Agent: "fake"})
	e.h.db.PutSession(store.Session{ID: "old", Team: lead.Team, Parent: meta.ID, Role: RoleHistory, Status: "handed_off", Agent: "fake"})
	e.h.db.PutSession(store.Session{ID: "stranger", Team: "other", Agent: "fake"})
	for _, p := range []string{backend + ":tc1", "old", "stranger", "nobody"} {
		b, _ := json.Marshal(DelegateRequest{Task: "x", Agent: "fake", Parent: p})
		res, err := http.Post(e.api.URL+"/v1/sessions/"+meta.ID+"/delegate", "application/json", strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 200 {
			t.Errorf("under %s: accepted", p)
		}
	}
}
