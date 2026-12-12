package team

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// postStatus posts body to path and returns the status code and body.
func (e *env) postStatus(t *testing.T, path string, body any) (int, string) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(e.api.URL+path, "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		out.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return res.StatusCode, out.String()
}

// leads are a team's members that show as its current lead: role lead
// and not handed off.
func leads(ts TeamStatus) []string {
	var out []string
	for _, m := range ts.Members {
		if m.Role == "lead" && m.Status != "handed_off" {
			out = append(out, m.ID)
		}
	}
	return out
}

// A hand-off leaves one current lead (F3, F4): the new session takes the
// old one's place in the team, the old one is history below it, and it is
// not handed off, resumed or prompted again. The hand-off sends nothing of
// its own (F6): the context waits for the next message.
func TestHandoffOneLead(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Dir: t.TempDir(), Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	old := ts.Lead
	e.idle(t, old, 0)
	if err := e.m.Prompt(ctx, old, turnScript(acptest.Step{Say: "first"})); err != nil {
		t.Fatal(err)
	}
	e.idle(t, old, 1)

	var hr OpResult
	e.post(t, "/v1/sessions/"+old+"/handoff", HandoffRequest{Agent: "fake2", How: "history"}, &hr)
	e.idle(t, hr.Session, 0)
	time.Sleep(300 * time.Millisecond)
	if meta, _ := e.m.Session(hr.Session); meta.Turns != 0 {
		t.Errorf("the hand-off sent a turn of its own: %d turns", meta.Turns)
	}
	e.get(t, "/v1/teams/"+ts.ID, &ts)
	if got := leads(ts); ts.Lead != hr.Session || len(got) != 1 || got[0] != hr.Session {
		t.Fatalf("team lead %q, leads %v; want only %s", ts.Lead, got, hr.Session)
	}
	o, _ := e.h.db.Session(old)
	n, _ := e.h.db.Session(hr.Session)
	if o.Role != RoleHistory || o.Status != "handed_off" || o.Parent != n.ID || n.Parent != "" || n.Role != "lead" || n.Origin != "handoff" {
		t.Fatalf("rows old=%+v new=%+v", o, n)
	}

	// Again: refused, whatever asks.
	if code, body := e.postStatus(t, "/v1/sessions/"+old+"/handoff", HandoffRequest{Agent: "fake"}); code != http.StatusConflict || !strings.Contains(body, "handed off") {
		t.Errorf("second hand-off: %d %s", code, body)
	}
	if code, _ := e.postStatus(t, "/v1/sessions/"+old+"/resume", struct{}{}); code != http.StatusConflict {
		t.Errorf("resume of a handed-off session: %d", code)
	}
	if err := e.m.Prompt(ctx, old, agentd.PromptRequest{Text: "hello"}); err == nil {
		t.Error("prompted a handed-off session")
	}
	// Its stop, ingested after the hand-off, leaves it handed off.
	e.h.ingest(agentd.Event{Session: old, Kind: agentd.EventStatus, Data: json.RawMessage(`{"status":"stopped"}`)})
	if o, _ := e.h.db.Session(old); o.Status != "handed_off" {
		t.Errorf("status %q after its stop", o.Status)
	}

	// The context goes with the person's next message.
	if err := e.m.Prompt(ctx, hr.Session, turnScript(acptest.Step{Say: "took over"})); err != nil {
		t.Fatal(err)
	}
	e.idle(t, hr.Session, 1)
	hist, _ := e.h.db.History(hr.Session)
	var ctxText string
	for _, m := range hist {
		for _, b := range m.Content {
			if b.Type == "context" {
				ctxText += b.Text
			}
		}
	}
	if !strings.Contains(ctxText, "[Paddock handoff]") {
		t.Errorf("no hand-off context with the next message: %+v", hist)
	}

	// Its model switched in place: the team's member row follows (F5).
	if _, err := e.m.SetConfig(ctx, hr.Session, agentd.ConfigSetRequest{ID: "model", Value: "fake-large"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "member model", 10*time.Second, func() bool {
		x, _ := e.h.db.Session(hr.Session)
		return x.Model == "fake-large"
	})
}

// Teams with several leads from hand-offs made before 0.0.7 (the owner's
// Hub: a lead handed off twice, both successors under it with role lead,
// the team's lead the first) are tidied into one current lead and history,
// once: a second run changes nothing.
func TestTidyHandoffs(t *testing.T) {
	e := newEnv(t)
	db := e.h.db
	team, err := db.CreateTeam(store.Team{Name: "Paddock"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(x store.Session) {
		t.Helper()
		x.Team, x.Kind = team.ID, store.KindAgent
		if err := db.PutSession(x); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // Updated in this order
	}
	put(store.Session{ID: "old000000001", Role: "lead", Name: "lead", Origin: "team", Status: "handed_off", Model: "claude/claude-opus-5-5"})
	put(store.Session{ID: "wrk000000001", Parent: "old000000001", Role: "worker", Name: "tests", Origin: "delegate", Status: "idle"})
	put(store.Session{ID: "sub000000001", Parent: "old000000001", Kind: store.KindSubagent, Role: "subagent", Status: "done"})
	put(store.Session{ID: "frk000000001", Parent: "old000000001", Role: "fork", Origin: "fork", Status: "idle"})
	put(store.Session{ID: "new000000001", Parent: "old000000001", Role: "lead", Name: "lead", Origin: "handoff", Status: "idle", Model: "codex/gpt-5.6-luna"})
	put(store.Session{ID: "new000000002", Parent: "old000000001", Role: "lead", Name: "lead", Origin: "handoff", Status: "idle", Model: "codex/gpt-6-sol"})
	if _, err := db.UpdateTeam(team.ID, func(x *store.Team) { x.Lead = "new000000001" }); err != nil {
		t.Fatal(err)
	}
	// The subagent row was written as an agent by put; make it one again.
	_, _ = db.UpdateSession("sub000000001", func(x *store.Session) { x.Kind = store.KindSubagent })

	check := func(run int) {
		t.Helper()
		ts, err := e.h.TeamStatus(team.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := leads(ts); ts.Lead != "new000000002" || len(got) != 1 || got[0] != "new000000002" {
			t.Fatalf("run %d: team lead %q, leads %v", run, ts.Lead, got)
		}
		want := map[string]struct{ parent, role, status string }{
			"new000000002": {"", "lead", "idle"},                        // the most recently active: current
			"old000000001": {"new000000002", RoleHistory, "handed_off"}, // its work goes on in the current one
			"new000000001": {"new000000002", RoleHistory, "handed_off"}, // a second successor beside it: history
			"wrk000000001": {"new000000002", "worker", "idle"},          // teammates move to the current lead
			"sub000000001": {"old000000001", "subagent", "done"},        // its own sub-agent stays
			"frk000000001": {"old000000001", "fork", "idle"},            // a fork of its conversation stays
		}
		for id, w := range want {
			x, _ := db.Session(id)
			if x.Parent != w.parent || x.Role != w.role || x.Status != w.status {
				t.Errorf("run %d: %s = parent %q role %q status %q; want %+v", run, id, x.Parent, x.Role, x.Status, w)
			}
		}
	}
	e.h.tidyHandoffs()
	check(1)
	e.h.tidyHandoffs()
	check(2)
	if err := e.h.Closed("new000000001"); err == nil || !strings.Contains(err.Error(), "new000000002") {
		t.Errorf("Closed(history) = %v", err)
	}
	if err := e.h.Closed("new000000002"); err != nil {
		t.Errorf("Closed(current) = %v", err)
	}
}

// An agent put under one that was handed off goes under the agent that
// took its place (the owner's Graph refused the drop: "was handed off to
// another agent: use that one").
func TestAttachUnderHandedOff(t *testing.T) {
	e := newEnv(t)
	var ts, other TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Dir: t.TempDir(), Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	old := ts.Lead
	e.idle(t, old, 0)
	var hr OpResult
	e.post(t, "/v1/sessions/"+old+"/handoff", HandoffRequest{Agent: "fake2", How: "history"}, &hr)
	e.idle(t, hr.Session, 0)
	e.post(t, "/v1/teams", CreateTeamRequest{Dir: t.TempDir(), Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &other)
	e.idle(t, other.Lead, 0)

	if got := e.h.holder(old); got != hr.Session {
		t.Fatalf("holder %s, want %s", got, hr.Session)
	}
	if _, err := e.h.AttachSession(context.Background(), other.Lead, AttachRequest{Parent: old}); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.h.db.Session(other.Lead); m.Parent != hr.Session || m.Team != ts.ID {
		t.Fatalf("attached under %q in team %q, want %s in %s", m.Parent, m.Team, hr.Session, ts.ID)
	}
	// The history itself is not moved.
	if _, err := e.h.AttachSession(context.Background(), old, AttachRequest{Parent: other.Lead}); err == nil || !strings.Contains(err.Error(), "kept as history") {
		t.Fatalf("moving the history: %v", err)
	}
}

// A hand-off to another program starts in Paddock's mode, not the old
// program's own mode id (Codex's ask, its read-only sandbox, made Claude
// Code plan); the same program keeps its own.
func TestHandoffMode(t *testing.T) {
	codex := agentd.Meta{Agent: "codex", Mode: "read-only", PermissionMode: "ask"}
	if got := handoffMode(codex, "claude"); got != "ask" {
		t.Errorf("codex ask to claude: %q, want ask", got)
	}
	if got := handoffMode(codex, "codex"); got != "read-only" {
		t.Errorf("codex to codex: %q, want read-only", got)
	}
	if got := handoffMode(agentd.Meta{Agent: "x", Mode: "custom"}, "y"); got != "custom" {
		t.Errorf("no Paddock mode: %q, want custom", got)
	}
}

func TestConcurrentHandoffCreatesOneSuccessor(t *testing.T) {
	e := newEnv(t)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Dir: t.TempDir(), Template: TemplateSingle, Lead: MemberSpec{Agent: "fake"}}, &ts)
	e.idle(t, ts.Lead, 0)
	start := make(chan struct{})
	results := make(chan error, 12)
	for range cap(results) {
		go func() {
			<-start
			_, err := e.h.Handoff(context.Background(), ts.Lead, HandoffRequest{Agent: "fake2", How: "fresh"})
			results <- err
		}()
	}
	close(start)
	var successes int
	for range cap(results) {
		if err := <-results; err == nil {
			successes++
		} else if !strings.Contains(err.Error(), "handed off") {
			t.Errorf("unexpected handoff error: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("%d successful handoffs, want one", successes)
	}
	members, err := e.h.db.TeamSessions(ts.ID)
	if err != nil {
		t.Fatal(err)
	}
	var successors int
	for _, member := range members {
		if member.Origin == "handoff" {
			successors++
		}
	}
	if successors != 1 {
		t.Fatalf("%d successors, want one", successors)
	}
}
