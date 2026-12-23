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

// A message to another team's agent, or to an agent on its own, is in the
// sender's team's feed as well as the recipient's, read again from the Hub
// (GET /v1/teams/{id}/messages, what the board reads).
func TestCrossTeamMessageInBothFeeds(t *testing.T) {
	e := newEnv(t)
	w := e.xteamWorld(t)
	if r := e.call(t, "a2", "send_message", map[string]any{"to": "b1", "text": "to the other team"}); r.IsError {
		t.Fatal(r.Joined())
	}
	if r := e.call(t, "a2", "send_message", map[string]any{"to": "s1", "text": "to the one alone"}); r.IsError {
		t.Fatal(r.Joined())
	}
	feed := func(team string) string {
		var ms []store.BusMessage
		e.get(t, "/v1/teams/"+team+"/messages", &ms)
		var texts []string
		for _, m := range ms {
			texts = append(texts, m.Text)
		}
		return strings.Join(texts, " | ")
	}
	if got := feed(w.a2.Team); !strings.Contains(got, "to the other team") || !strings.Contains(got, "to the one alone") {
		t.Errorf("sender's team feed %q, want both messages", got)
	}
	if got := feed(w.b1.Team); !strings.Contains(got, "to the other team") || strings.Contains(got, "to the one alone") {
		t.Errorf("recipient's team feed %q, want only its message", got)
	}
}

// "place/name" is split at whichever "/" or "·" finds the agent: a task's
// title may hold one itself.
func TestCrossTeamAddressWithSlashInPlace(t *testing.T) {
	e := newEnv(t)
	e.xteamWorld(t)
	tc, err := e.h.db.CreateTeam(store.Team{Title: "A/B tests", Template: TemplateSingle, Lead: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	e.put(t, store.Session{ID: "c1", Kind: store.KindAgent, Name: "评审", Role: "lead", Team: tc.ID})
	if r := e.call(t, "a2", "send_message", map[string]any{"to": "A/B tests/评审", "text": "ab?"}); r.IsError {
		t.Fatalf("task with a slash: %s", r.Joined())
	}
	if got := e.h.takeUnread("c1"); !strings.Contains(got, "ab?") {
		t.Errorf("c1 read %q", got)
	}
}

// wait_for_message from someone it cannot find is an error naming whom it
// can wait for, not a wait for anyone.
func TestWaitForUnknownSender(t *testing.T) {
	e := newEnv(t)
	e.xteamWorld(t)
	r := e.call(t, "a2", "wait_for_message", map[string]any{"from": "nobody", "timeout_seconds": 1})
	if !r.IsError {
		t.Fatalf("waited: %s", r.Joined())
	}
	for _, want := range []string{`"nobody"`, `"Lead"`, `"you"`} {
		if !strings.Contains(r.Joined(), want) {
			t.Errorf("error %q, missing %s", r.Joined(), want)
		}
	}
}

// One delivery from several senders names each message's reply target;
// from one sender, the hint at the end names it.
func TestReplyTargetPerMessage(t *testing.T) {
	e := newEnv(t)
	w := e.xteamWorld(t)
	if r := e.call(t, "a1", "send_message", map[string]any{"to": "后端", "text": "from the lead"}); r.IsError {
		t.Fatal(r.Joined())
	}
	if r := e.call(t, "b1", "send_message", map[string]any{"to": "a2", "text": "from the other team"}); r.IsError {
		t.Fatal(r.Joined())
	}
	got := e.h.takeUnread(w.a2.ID)
	for _, want := range []string{`from Lead (reply to: "Lead")`, `(another team) (reply to: "b1")`, "to the sender each message names"} {
		if !strings.Contains(got, want) {
			t.Errorf("a2 read %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, `(to: "b1")`) {
		t.Errorf("one reply target for both: %q", got)
	}
}

func TestProjectByFolder(t *testing.T) {
	ps := []store.Project{{ID: "p1", Repo: "/code/textus"}, {ID: "p2", Repo: "/code/textus/app"}, {ID: "p3", Repo: "/code/other"}}
	for _, c := range []struct{ repo, dir, want string }{
		{"/code/textus", "", "p1"},
		{"", "/code/textus/app/src", "p2"},
		{"/code/textus/.paddock/worktrees/x", "", "p1"},
		{"/code/textusx", "", ""},
		{"", "", ""},
	} {
		if got := projectByFolder(ps, c.repo, c.dir); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.repo, c.dir, got, c.want)
		}
	}
}
