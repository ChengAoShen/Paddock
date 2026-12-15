package team

import (
	"strings"
	"testing"

	"paddock/internal/store"
)

// xteamWorld is two projects: P1 with team A (lead a1, member a2 后端)
// and a solo agent s; P2 with team B (b1 前端) on the task "Site".
type xteamWorld struct {
	p1, p2        store.Project
	a1, a2, s, b1 store.Session
}

func (e *env) xteamWorld(t *testing.T) xteamWorld {
	t.Helper()
	var w xteamWorld
	var err error
	if w.p1, err = e.h.db.ProjectFor(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if w.p2, err = e.h.db.ProjectFor(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	w.a1 = store.Session{ID: "a1", Kind: store.KindAgent, Name: "Lead", Role: "lead"}
	w.a2 = store.Session{ID: "a2", Kind: store.KindAgent, Name: "后端", Parent: "a1"}
	ta := e.team(t, "a1", w.a1, w.a2)
	w.a1.Team, w.a2.Team = ta.ID, ta.ID
	w.s = store.Session{ID: "s1", Kind: store.KindAgent, Title: "Alone"}
	e.put(t, w.s)
	tb, err := e.h.db.CreateTeam(store.Team{Title: "Site", Project: w.p2.ID, Template: TemplateSingle, Lead: "b1"})
	if err != nil {
		t.Fatal(err)
	}
	w.b1 = store.Session{ID: "b1", Kind: store.KindAgent, Name: "前端", Role: "lead", Team: tb.ID}
	e.put(t, w.b1)
	if err := e.h.db.SetProject([]string{"a1", "a2", "s1"}, w.p1.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.h.db.SetProject([]string{"b1"}, w.p2.ID); err != nil {
		t.Fatal(err)
	}
	return w
}

// An agent writes to another team's agent by session id or
// "project/name"; a bare name only reaches a teammate. The message names
// the sender's team, and the reply goes to its session id.
func TestCrossTeamMessage(t *testing.T) {
	e := newEnv(t)
	w := e.xteamWorld(t)

	if r := e.call(t, "a2", "send_message", map[string]any{"to": "前端", "text": "hi"}); !r.IsError {
		t.Fatalf("a bare name reached another team: %s", r.Joined())
	}
	r := e.call(t, "a2", "send_message", map[string]any{"to": w.p2.Name + "/前端", "text": "which port?"})
	if r.IsError {
		t.Fatalf("project/name: %s", r.Joined())
	}
	got := e.h.takeUnread("b1")
	for _, want := range []string{"from " + w.p1.Name + "·后端 (another team)", "which port?", `to: "a2"`} {
		if !strings.Contains(got, want) {
			t.Errorf("b1 read %q, missing %q", got, want)
		}
	}
	// by session id, and from a solo agent (which stays solo)
	if r := e.call(t, "s1", "send_message", map[string]any{"to": "b1", "text": "hello"}); r.IsError {
		t.Fatalf("solo by id: %s", r.Joined())
	}
	if e.row(t, "s1").Team != "" {
		t.Error("a solo sender was put in a team")
	}
	// the reply by id reaches a2
	if r := e.call(t, "b1", "send_message", map[string]any{"to": "a2", "text": "3000"}); r.IsError {
		t.Fatalf("reply: %s", r.Joined())
	}
	if got := e.h.takeUnread("a2"); !strings.Contains(got, "Site·前端") || !strings.Contains(got, "3000") {
		t.Errorf("a2 read %q", got)
	}
	// no delegating across teams
	if r := e.call(t, "a1", "delegate", map[string]any{"to": "b1", "task": "do it"}); !r.IsError || !strings.Contains(r.Joined(), "not on your team") {
		t.Errorf("delegate across teams: %s", r.Joined())
	}
}

// A project that turns messages between teams off neither takes them
// nor sends them, and list_agents leaves its agents out.
func TestCrossTeamOffSwitch(t *testing.T) {
	e := newEnv(t)
	w := e.xteamWorld(t)
	var st ProjectSettings
	e.get(t, "/v1/projects/"+w.p2.ID+"/settings", &st)
	if !st.AllowOtherTeams {
		t.Fatal("on by default")
	}
	if code := e.putJSON(t, "/v1/projects/"+w.p2.ID+"/settings", ProjectSettings{AllowOtherTeams: false}, &st); code != 200 || st.AllowOtherTeams {
		t.Fatalf("PUT: %d %+v", code, st)
	}
	if r := e.call(t, "a2", "send_message", map[string]any{"to": "b1", "text": "hi"}); !r.IsError || !strings.Contains(r.Joined(), "does not take messages") {
		t.Errorf("into a closed project: %s", r.Joined())
	}
	if r := e.call(t, "b1", "send_message", map[string]any{"to": "a2", "text": "hi"}); !r.IsError || !strings.Contains(r.Joined(), "your project") {
		t.Errorf("out of a closed project: %s", r.Joined())
	}
	if l := e.call(t, "a2", "list_agents", map[string]any{"all": true}).Joined(); strings.Contains(l, `"b1"`) || !strings.Contains(l, `"s1"`) {
		t.Errorf("list_agents all: %s", l)
	}
	// teammates still talk
	if r := e.call(t, "a2", "send_message", map[string]any{"to": "Lead", "text": "ok"}); r.IsError {
		t.Errorf("teammate: %s", r.Joined())
	}
	// list_teammates is list_agents' old name: the team only
	if l := e.call(t, "a2", "list_teammates", nil).Joined(); !strings.Contains(l, `"Lead"`) || strings.Contains(l, "s1") {
		t.Errorf("list_teammates: %s", l)
	}
}
