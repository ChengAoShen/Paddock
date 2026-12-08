package team

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

func (e *env) put(t *testing.T, xs ...store.Session) {
	t.Helper()
	for _, x := range xs {
		if x.Agent == "" {
			x.Agent = "fake"
		}
		if err := e.h.db.PutSession(x); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *env) row(t *testing.T, id string) store.Session {
	t.Helper()
	x, err := e.h.db.Session(id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func (e *env) prefixOf(id string) string {
	e.h.mu.Lock()
	defer e.h.mu.Unlock()
	return strings.Join(e.h.prefix[id], "\n")
}

func (e *env) team(t *testing.T, lead string, members ...store.Session) store.Team {
	t.Helper()
	tm, err := e.h.db.CreateTeam(store.Team{Template: TemplateLead, Lead: lead})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range members {
		x.Team = tm.ID
		e.put(t, x)
	}
	return tm
}

// A solo agent dropped on another solo agent: the target leads a new team
// with it below; both are told.
func TestAttachSoloUnderSolo(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.put(t, store.Session{ID: "a", Title: "Fix login"}, store.Session{ID: "b", Title: "Build API", Agent: "fake2"})

	res, err := e.h.AttachSession(ctx, "a", AttachRequest{Parent: "b"})
	if err != nil {
		t.Fatal(err)
	}
	a, b := e.row(t, "a"), e.row(t, "b")
	if b.Team == "" || a.Team != b.Team || a.Parent != "b" || a.Role != "worker" {
		t.Fatalf("a=%+v b=%+v", a, b)
	}
	tm, _ := e.h.db.Team(b.Team)
	if tm.Lead != "b" || b.Role != "lead" {
		t.Fatalf("team %+v, b role %q", tm, b.Role)
	}
	if a.Name == "" || strings.EqualFold(a.Name, b.Name) {
		t.Fatalf("names: a %q b %q", a.Name, b.Name)
	}
	if !strings.Contains(res.Note, "now works under") {
		t.Fatalf("note %q", res.Note)
	}
	if p := e.prefixOf("a"); !strings.Contains(p, "you now work under") || !strings.Contains(p, b.Name) {
		t.Fatalf("a's note: %q", p)
	}
	if p := e.prefixOf("b"); !strings.Contains(p, a.Name) {
		t.Fatalf("b's note: %q", p)
	}
	ts, err := e.h.TeamStatus(b.Team)
	if err != nil || len(ts.Members) != 2 {
		t.Fatalf("status %+v %v", ts, err)
	}
}

func TestAttachRefuses(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.put(t, store.Session{ID: "l"})
	tm := e.team(t, "l", store.Session{ID: "l", Role: "lead", Name: "lead"},
		store.Session{ID: "w", Parent: "l", Name: "后端", Role: "worker"},
		store.Session{ID: "c", Parent: "w", Name: "测试", Role: "worker"})
	e.put(t, store.Session{ID: "sub", Kind: store.KindSubagent, Parent: "w", Team: tm.ID},
		store.Session{ID: "old", Status: "handed_off"})
	for _, c := range []struct{ id, parent, want string }{
		{"w", "w", "itself"},
		{"w", "c", "cannot be its lead"},
		{"l", "c", "cannot be its lead"},
		{"w", "l", "already works under"},
		{"w", "sub", "sub-agent"},
		{"w", "old", "handed off"},
		{"w", "nosuch", "no session"},
		{"w", "", "give the agent"},
	} {
		_, err := e.h.AttachSession(ctx, c.id, AttachRequest{Parent: c.parent})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s under %s: %v, want %q", c.id, c.parent, err, c.want)
		}
	}
	if x := e.row(t, "w"); x.Parent != "l" || x.Team != tm.ID {
		t.Fatalf("refused moves changed w: %+v", x)
	}
}

// A worker moves to another team with what is below it; its old team
// keeps its lead.
func TestAttachWorkerToOtherTeam(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	t1 := e.team(t, "l1", store.Session{ID: "l1", Role: "lead", Name: "lead"},
		store.Session{ID: "w", Parent: "l1", Name: "后端", Role: "worker"},
		store.Session{ID: "c", Parent: "w", Name: "测试", Role: "worker"},
		store.Session{ID: "x", Parent: "l1", Name: "文档", Role: "worker"})
	t2 := e.team(t, "l2", store.Session{ID: "l2", Role: "lead", Name: "lead"},
		store.Session{ID: "y", Parent: "l2", Name: "测试", Role: "worker"})

	if _, err := e.h.AttachSession(ctx, "w", AttachRequest{Parent: "y"}); err != nil {
		t.Fatal(err)
	}
	w, c := e.row(t, "w"), e.row(t, "c")
	if w.Team != t2.ID || w.Parent != "y" || c.Team != t2.ID || c.Parent != "w" {
		t.Fatalf("w=%+v c=%+v", w, c)
	}
	if c.Name == "测试" {
		t.Fatalf("c's name clashes with y's: %q", c.Name)
	}
	if x := e.row(t, "x"); x.Team != t1.ID {
		t.Fatalf("x left its team: %+v", x)
	}
	if tm, _ := e.h.db.Team(t1.ID); tm.Lead != "l1" || tm.Status == statusMerged {
		t.Fatalf("old team %+v", tm)
	}
	if p := e.prefixOf("l1"); !strings.Contains(p, "no longer works under you") {
		t.Fatalf("old lead's note: %q", p)
	}
}

// A team's lead moves with its whole team; the emptied team leaves the
// board.
func TestAttachLeadMovesTeam(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	t1 := e.team(t, "l1", store.Session{ID: "l1", Role: "lead", Name: "lead"},
		store.Session{ID: "w", Parent: "l1", Name: "后端", Role: "worker"},
		store.Session{ID: "loose", Name: "merger", Role: "merger"}) // top-level, no parent
	e.put(t, store.Session{ID: "s", Name: "lead", NameSource: store.NameSystem})
	if _, err := e.h.Send(store.BusMessage{Team: t1.ID, From: "w", FromName: "后端", To: "l1", Kind: "report", Text: "Report (done): ok"}, []string{"l1"}); err != nil {
		t.Fatal(err)
	}

	if _, err := e.h.AttachSession(ctx, "l1", AttachRequest{Parent: "s"}); err != nil {
		t.Fatal(err)
	}
	s, l1 := e.row(t, "s"), e.row(t, "l1")
	if s.Team == "" || s.Team == t1.ID || l1.Team != s.Team || l1.Parent != "s" || l1.Role != "worker" {
		t.Fatalf("s=%+v l1=%+v", s, l1)
	}
	// The old lead is named after its program as people know it, not its id.
	if l1.Name != "Fake" {
		t.Fatalf("l1's name %q (s %q), want the program's name", l1.Name, s.Name)
	}
	// The merged team's messages are the new team's.
	if msgs, _ := e.h.db.TeamMessages(s.Team, 0); len(msgs) != 1 || msgs[0].Text != "Report (done): ok" {
		t.Fatalf("messages of the team now: %+v", msgs)
	}
	for _, id := range []string{"w", "loose"} {
		if x := e.row(t, id); x.Team != s.Team || x.Parent != "l1" {
			t.Fatalf("%s: %+v", id, x)
		}
	}
	if tm, _ := e.h.db.Team(t1.ID); tm.Status != statusMerged {
		t.Fatalf("old team %+v", tm)
	}
	var list []TeamStatus
	e.get(t, "/v1/teams", &list)
	if len(list) != 1 || list[0].ID != s.Team || len(list[0].Members) != 4 {
		t.Fatalf("teams %+v", list)
	}
}

// Over HTTP; then detach: an agent with others below it leads them in a
// team of its own, one alone is solo.
func TestAttachDetachHTTP(t *testing.T) {
	e := newEnv(t)
	e.put(t, store.Session{ID: "a"}, store.Session{ID: "b"}, store.Session{ID: "c"})
	var res OpResult
	e.post(t, "/v1/sessions/a/attach", AttachRequest{Parent: "b"}, &res)
	e.post(t, "/v1/sessions/c/attach", AttachRequest{Parent: "a"}, &res)
	team := e.row(t, "b").Team
	if a, c := e.row(t, "a"), e.row(t, "c"); a.Team != team || c.Team != team || c.Parent != "a" {
		t.Fatalf("a=%+v c=%+v", a, c)
	}
	res2, err := http.Post(e.api.URL+"/v1/sessions/a/attach", "application/json", strings.NewReader(`{"parent":"c"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res2.Body)
	res2.Body.Close()
	if res2.StatusCode != http.StatusBadRequest {
		t.Fatalf("cycle: %d %s", res2.StatusCode, body)
	}

	e.post(t, "/v1/sessions/a/detach", map[string]string{}, &res)
	a, c := e.row(t, "a"), e.row(t, "c")
	if a.Parent != "" || a.Team == "" || a.Team == team || c.Team != a.Team || c.Parent != "a" {
		t.Fatalf("a=%+v c=%+v", a, c)
	}
	if tm, _ := e.h.db.Team(a.Team); tm.Lead != "a" {
		t.Fatalf("a's team %+v", tm)
	}
	e.post(t, "/v1/sessions/c/detach", map[string]string{}, &res)
	if c := e.row(t, "c"); c.Team != "" || c.Parent != "" {
		t.Fatalf("c=%+v", c)
	}
	if _, err := e.h.DetachSession(context.Background(), "a"); err == nil || !strings.Contains(err.Error(), "leads its team") {
		t.Fatalf("detach a lead: %v", err)
	}
}

// noticesOf are the notice texts logged in a session's conversation.
func (e *env) noticesOf(t *testing.T, id string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ch, err := e.m.Events(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for ev := range ch {
		if ev.Kind == agentd.EventNotice {
			var d struct{ Message string }
			_ = json.Unmarshal(ev.Data, &d)
			out = append(out, d.Message)
		}
	}
	return out
}

// Each side of an attach reads a notice worded for it, not the same
// sentence (ambiguous when the names are generic).
func TestAttachNoticesAreWordedPerReader(t *testing.T) {
	e := newEnv(t)
	a, p, old := e.worker(t), e.worker(t), e.worker(t)
	ctx := context.Background()
	if _, err := e.h.AttachSession(ctx, a.ID, AttachRequest{Parent: old.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.h.AttachSession(ctx, a.ID, AttachRequest{Parent: p.ID}); err != nil {
		t.Fatal(err)
	}
	join := func(id string) string { return strings.Join(e.noticesOf(t, id), "\n") }
	if got := join(a.ID); !strings.Contains(got, "You now work under") {
		t.Errorf("moved agent: %q", got)
	}
	if got := join(p.ID); !strings.Contains(got, "now works under you") || strings.Contains(got, "You now work") {
		t.Errorf("new parent: %q", got)
	}
	if got := join(old.ID); !strings.Contains(got, "no longer works under you: it moved under") {
		t.Errorf("old parent: %q", got)
	}
}
