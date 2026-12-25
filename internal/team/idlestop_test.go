package team

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/store"
)

// promptLogged says a prompt with text reached id's agent.
func promptLogged(e *env, id, text string) bool {
	for _, ev := range e.h.ReadLog(id) {
		if ev.Kind == agentd.EventPrompt && strings.Contains(string(ev.Data), text) {
			return true
		}
	}
	return false
}

// A conversation the person made, in no team, is stopped by the idle stop
// after the set time like a member; a message to it resumes it and is
// handed over.
func TestIdleStopPersonsConversation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	w := e.bench().Worker(t)
	x, err := e.h.db.Session(w.ID)
	if err != nil || x.Team != "" || x.Kind != store.KindAgent {
		t.Fatalf("not a solo conversation: %+v %v", x, err)
	}
	if got := e.h.ReclaimIdle(ctx, time.Now()); slices.Contains(got, w.ID) {
		t.Fatalf("stopped at once: %v", got)
	}
	later := time.Now().Add(DefaultIdleStop + time.Minute)
	if got := e.h.ReclaimIdle(ctx, later); !slices.Contains(got, w.ID) {
		t.Fatalf("stopped %v, want the conversation %s", got, w.ID)
	}
	if m, _ := e.m.Session(w.ID); m.Status != agentd.StatusStopped || m.StopReason != agentd.StopIdle {
		t.Fatalf("conversation %s %q", m.Status, m.StopReason)
	}
	if _, err := e.h.Send(store.BusMessage{From: store.ToHuman, To: w.ID, Kind: "message", Text: "wake up please"}, []string{w.ID}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed and given the message", 30*time.Second, func() bool {
		in, _ := e.h.db.Inbox(w.ID, true)
		m, _ := e.m.Session(w.ID)
		return len(in) == 0 && m.Status == agentd.StatusIdle && promptLogged(e, w.ID, "wake up please")
	})
}

// Who the idle stop may end: every agent conversation but the secretary,
// a sub-agent and a seat handed off or kept as history.
func TestIdleStoppable(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		name string
		x    store.Session
		meta agentd.Meta
		want bool
	}{
		{"person's conversation", store.Session{Kind: store.KindAgent}, agentd.Meta{}, true},
		{"lead", store.Session{Kind: store.KindAgent, Team: "t1", Origin: "team"}, agentd.Meta{}, true},
		{"fork", store.Session{Kind: store.KindAgent, Origin: "fork"}, agentd.Meta{}, true},
		{"advisor", store.Session{Kind: store.KindAdvisor}, agentd.Meta{Role: agentd.RoleAdvisor}, true},
		{"side thread", store.Session{Kind: store.KindSide}, agentd.Meta{SideOf: "p"}, true},
		{"secretary", store.Session{Kind: store.KindSecretary}, agentd.Meta{Role: agentd.RoleSecretary}, false},
		{"secretary by role", store.Session{Kind: store.KindAgent}, agentd.Meta{Role: agentd.RoleSecretary}, false},
		{"sub-agent", store.Session{Kind: store.KindSubagent}, agentd.Meta{}, false},
		{"handed off", store.Session{Kind: store.KindAgent, Status: "handed_off"}, agentd.Meta{}, false},
		{"history", store.Session{Kind: store.KindAgent, Role: RoleHistory}, agentd.Meta{}, false},
	} {
		if got := e.h.idleStoppable(c.x, c.meta); got != c.want {
			t.Errorf("%s: idleStoppable %v, want %v", c.name, got, c.want)
		}
	}
}

// A conversation with a background task running is never stopped.
func TestIdleStopKeepsBackgroundTask(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	w := e.bench().Worker(t)
	if err := e.m.Prompt(ctx, w.ID, agentd.PromptRequest{Text: "bg"}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, w.ID, 1)
	x, _ := e.h.db.Session(w.ID)
	meta, _ := e.m.Session(w.ID)
	later := time.Now().Add(DefaultIdleStop + time.Minute)
	if got := e.h.keepAwake(ctx, x, meta, later, DefaultIdleStop); got != "background task" {
		t.Fatalf("keepAwake %q, want background task", got)
	}
	if got := e.h.ReclaimIdle(ctx, later); slices.Contains(got, w.ID) {
		t.Fatalf("stopped with a background task running: %v", got)
	}
}

// A pending approval keeps up the session that asked and the delegator
// that must answer it.
func TestIdleStopKeepsApprovals(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var team TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Approvals", Dir: t.TempDir(), Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake", Mode: "edit"}}, &team)
	lead, _ := e.h.db.Session(team.Lead)
	waitFor(t, "lead idle", 30*time.Second, func() bool { m, err := e.m.Session(lead.ID); return err == nil && m.Status == agentd.StatusIdle })
	worker, _, err := e.h.spawnWorker(ctx, lead, team.ID, MemberSpec{Agent: "fake", Mode: "ask"}, workerName{By: lead.ID, Name: "Worker"}, "worker", "", "delegate")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "worker idle", 30*time.Second, func() bool { m, err := e.m.Session(worker.ID); return err == nil && m.Status == agentd.StatusIdle })
	script := acptest.Script(acptest.Step{Tool: "request_mode", Args: args(map[string]string{"mode": "edit", "reason": "work in checkout"})})
	if err := e.m.Prompt(ctx, worker.ID, agentd.PromptRequest{Text: script}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the worker's mode request", 10*time.Second, func() bool {
		for _, a := range e.m.Approvals() {
			if a.Session == worker.ID && a.Type == agentd.ApprovalMode {
				return true
			}
		}
		return false
	})
	later := time.Now().Add(DefaultIdleStop + time.Minute)
	// The request is told to the delegator, which works on that for a
	// moment: what keeps it up once it is idle again is what is asked.
	got := ""
	waitFor(t, "the delegator idle again, kept up by the request", 30*time.Second, func() bool {
		lm, _ := e.m.Session(lead.ID)
		got = e.h.keepAwake(ctx, lead, lm, later, DefaultIdleStop)
		return got == "a teammate's approval to answer"
	})
	wx, _ := e.h.db.Session(worker.ID)
	wm, _ := e.m.Session(worker.ID)
	if got = e.h.keepAwake(ctx, wx, wm, later, DefaultIdleStop); got == "" {
		t.Error("the asking worker would be stopped")
	}
	wm.Status = agentd.StatusIdle // its own request, whatever its status says
	if got := e.h.keepAwake(ctx, wx, wm, later, DefaultIdleStop); got != "approval" {
		t.Errorf("asking worker: keepAwake %q, want approval", got)
	}
	if got := e.h.ReclaimIdle(ctx, later); slices.Contains(got, lead.ID) || slices.Contains(got, worker.ID) {
		t.Errorf("ReclaimIdle stopped %v with an approval pending", got)
	}
}

// A message to a member the person stopped does not wake it: the sender
// is told, the message stays unread, and it is handed over once the
// member is restarted.
func TestMessageToStoppedMemberWaits(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, gitRepo(t), true)
	lead, _ := e.h.db.Session(ts.Lead)
	if err := e.m.Stop(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	res, err := e.h.SendFromAgent(lead, w.Name, "read me later", nil, "message")
	if err != nil || res.IsError {
		t.Fatal(res.Joined(), err)
	}
	if want := w.Name + " is stopped; it will read this when restarted."; !strings.Contains(res.Joined(), want) {
		t.Errorf("answer %q, want it to say %q", res.Joined(), want)
	}
	e.h.sweepOnce() // a sweep, whenever it runs, leaves it stopped
	if m, _ := e.m.Session(w.ID); m.Status != agentd.StatusStopped {
		t.Fatalf("a message woke a member the person stopped: %s", m.Status)
	}
	if in, _ := e.h.db.Inbox(w.ID, true); len(in) != 1 {
		t.Fatalf("unread %d, want the message kept", len(in))
	}
	if _, err := e.m.Resume(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the message handed over after the restart", 30*time.Second, func() bool {
		in, _ := e.h.db.Inbox(w.ID, true)
		return len(in) == 0 && promptLogged(e, w.ID, "read me later")
	})

	// An idle stop is not named: the message wakes it.
	e.idle(t, w.ID, 1)
	if err := e.m.StopIdleSession(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	res, err = e.h.SendFromAgent(lead, w.Name, "wake for this", nil, "message")
	if err != nil || res.IsError || strings.Contains(res.Joined(), "stopped") {
		t.Fatalf("answer %q %v", res.Joined(), err)
	}
	waitFor(t, "the asleep member woken by the message", 30*time.Second, func() bool {
		return promptLogged(e, w.ID, "wake for this")
	})
}

// The person's message to a member the person stopped brings it back, as
// typing in its conversation does, and is handed over; a teammate's
// message to it leaves it stopped (TestMessageToStoppedMemberWaits).
func TestPersonsMessageResumesStoppedMember(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, gitRepo(t), true)
	if err := e.m.Stop(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.m.Session(w.ID); m.Status != agentd.StatusStopped || m.StopReason == agentd.StopIdle {
		t.Fatalf("not stopped by the person: %s %q", m.Status, m.StopReason)
	}
	if _, err := e.h.HumanSend(ts.ID, w.Name, "come back for this", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the stopped member resumed and given the message", 30*time.Second, func() bool {
		in, _ := e.h.db.Inbox(w.ID, true)
		m, _ := e.m.Session(w.ID)
		return len(in) == 0 && m.Status != agentd.StatusStopped && promptLogged(e, w.ID, "come back for this")
	})
}
