package agentd

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// goalTimes makes the goal's waits short for a test.
func goalTimes(t *testing.T) {
	q, d, a, r := goalQuiet, goalDecideWait, acceptWait, defaultGoalRounds
	t.Cleanup(func() { goalQuiet, goalDecideWait, acceptWait, defaultGoalRounds = q, d, a, r })
	goalQuiet, goalDecideWait, acceptWait = 300*time.Millisecond, 200*time.Millisecond, time.Second
}

// goalWatch follows a session's events: the goal as each "goal" event
// tells it, the prompts the goal sent, what the agent said.
type goalWatch struct {
	t       *testing.T
	ch      <-chan Event
	goal    *SessionGoal
	prompts []string
	said    []string
}

func watchGoal(t *testing.T, m *Manager, id string) *goalWatch {
	ch, err := m.Events(context.Background(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	return &goalWatch{t: t, ch: ch}
}

// until reads events until ok holds of the goal.
func (w *goalWatch) until(what string, ok func(g *SessionGoal) bool) SessionGoal {
	w.t.Helper()
	timeout := time.After(15 * time.Second)
	for {
		if w.goal != nil && ok(w.goal) {
			return *w.goal
		}
		select {
		case e, open := <-w.ch:
			if !open {
				w.t.Fatalf("%s: events ended", what)
			}
			switch e.Kind {
			case EventGoal:
				w.goal = nil
				_ = json.Unmarshal(e.Data, &w.goal)
			case EventPrompt:
				var p PromptRecord
				_ = json.Unmarshal(e.Data, &p)
				if p.Origin == OriginGoal {
					w.prompts = append(w.prompts, p.Text)
				}
			case EventUpdate:
				var n acp.SessionNotification
				_ = json.Unmarshal(e.Data, &n)
				if n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil {
					w.said = append(w.said, n.Update.Content.Text)
				}
			}
		case <-timeout:
			w.t.Fatalf("%s: goal is %+v; goal prompts %q; said %q", what, w.goal, w.prompts, w.said)
		}
	}
}

func state(s string) func(g *SessionGoal) bool {
	return func(g *SessionGoal) bool { return g.State == s && g.By != "" }
}

// An agent without a goal of its own gets Paddock's rounds through the one
// goal request: each round is a prompt; a reply without "GOAL DONE" gets
// the next round until the rounds run out (paused); a resume gives more;
// stop ends it; a reply with the line GOAL DONE is done. "/goal …" typed
// as a message is the same request.
func TestGoalPaddockRounds(t *testing.T) {
	goalTimes(t)
	m := newManager(t)
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	r := &Remote{Base: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	w := watchGoal(t, m, meta.ID)
	// Set before the agent is up: it starts when it is.
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/goal", GoalRequest{Action: "set", Objective: "keep going", MaxRounds: 2}, nil); err != nil {
		t.Fatal(err)
	}
	g := w.until("rounds run out", state(GoalPaused))
	if g.By != GoalByPaddock || g.Round != 2 || g.Reason != GoalReasonRounds || g.Objective != "keep going" || g.Started.IsZero() {
		t.Errorf("after the rounds: %+v", g)
	}
	if len(w.prompts) != 2 || !strings.Contains(w.prompts[0], "Goal:\nkeep going") || !strings.HasPrefix(w.prompts[1], "Round 2:") {
		t.Errorf("round prompts = %q", w.prompts)
	}
	if got := m.get(meta.ID).Meta().Goal; got == nil || got.State != GoalPaused {
		t.Errorf("meta's goal = %+v", got)
	}

	// Resume: another defaultGoalRounds, here 1.
	defaultGoalRounds = 1
	if err := r.do(ctx, "POST", "/v1/sessions/"+meta.ID+"/goal", GoalRequest{Action: "resume"}, nil); err != nil {
		t.Fatal(err)
	}
	g = w.until("resumed", func(g *SessionGoal) bool { return g.State == GoalPaused && g.Round == 3 })
	if g.MaxRounds != 3 || len(w.prompts) != 3 {
		t.Errorf("after the resume: %+v, prompts %d", g, len(w.prompts))
	}
	// Stop ends it; stopping it again takes it away.
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	w.until("stopped", state(GoalStopped))
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "clear"}); err != nil {
		t.Fatal(err)
	}
	if m.get(meta.ID).Meta().Goal != nil {
		t.Error("a stopped goal cleared stays")
	}

	// Typed: the agent's reply (the fake says the prompt back) has the
	// line GOAL DONE.
	if err := r.Prompt(ctx, meta.ID, PromptRequest{Text: "/goal GOAL DONE"}); err != nil {
		t.Fatal(err)
	}
	g = w.until("done", state(GoalDone))
	if g.Round != 1 || g.Ended.IsZero() {
		t.Errorf("done: %+v", g)
	}
	// And GOAL BLOCKED fails it with the agent's reason.
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "GOAL BLOCKED: no key"}); err != nil {
		t.Fatal(err)
	}
	g = w.until("blocked", state(GoalFailed))
	if g.Reason != GoalReasonBlocked || g.Note != "no key" {
		t.Errorf("blocked: %+v", g)
	}
}

// A program with a goal of its own (it lists the goal command) gets it
// through the same request: set is "/goal <objective>" as a turn; with no
// state reported, the goal is done once the turn ended and the agent was
// quiet; reported (Codex), its status is the state. Stop cancels the
// goal's turn and clears the program's goal through its goal request; a
// program without one (Claude Code) gets "/goal clear"; pause and resume
// go to the request.
func TestGoalProgram(t *testing.T) {
	goalTimes(t)
	m := fakeWith(t, map[string]string{acptest.CommandsEnv: "goal,compact"})
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	w := watchGoal(t, m, meta.ID)
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "ship it"}); err != nil {
		t.Fatal(err)
	}
	g := w.until("quiet: done", state(GoalDone))
	if g.By != GoalByProgram || g.Round != 0 || len(w.prompts) != 1 || w.prompts[0] != "/goal ship it" {
		t.Errorf("program goal: %+v, prompts %q", g, w.prompts)
	}

	// Reported: done when the program says complete, with what it used.
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "/goal report back"}); err != nil {
		t.Fatal(err)
	}
	g = w.until("reported done", func(g *SessionGoal) bool { return g.Objective == "report back" && g.State == GoalDone })
	if g.TokensUsed != 42 {
		t.Errorf("reported: %+v", g)
	}

	// Pause, resume and stop a goal that works until it is stopped.
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "hold on"}); err != nil {
		t.Fatal(err)
	}
	w.until("running", state(GoalRunning))
	waitStatus(t, m, meta.ID, StatusRunning)
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "pause"}); err != nil {
		t.Fatal(err)
	}
	w.until("paused", state(GoalPaused))
	waitStatus(t, m, meta.ID, StatusIdle) // its turn was cancelled
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "resume"}); err != nil {
		t.Fatal(err)
	}
	w.until("resumed", state(GoalRunning))
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	w.until("stopped", state(GoalStopped))
	w.until("the program's goal request", func(*SessionGoal) bool {
		return strings.Contains(strings.Join(w.said, "|"), "goal: pause|goal: resume|goal: clear")
	})
	waitStatus(t, m, meta.ID, StatusIdle)

	// Without the goal request: "/goal clear" as a turn.
	m2 := fakeWith(t, map[string]string{acptest.CommandsEnv: "goal", acptest.NoGoalEnv: "1"})
	meta2, err := m2.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	w2 := watchGoal(t, m2, meta2.ID)
	if err := m2.Goal(ctx, meta2.ID, GoalRequest{Action: "set", Objective: "hold it"}); err != nil {
		t.Fatal(err)
	}
	w2.until("running", state(GoalRunning))
	waitStatus(t, m2, meta2.ID, StatusRunning)
	if err := m2.Goal(ctx, meta2.ID, GoalRequest{Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	w2.until("cleared by command", func(g *SessionGoal) bool {
		return g.State == GoalStopped && strings.Contains(strings.Join(w2.said, "|"), "goal cleared")
	})
	if n := len(w2.prompts); n != 2 || w2.prompts[1] != "/goal clear" {
		t.Errorf("prompts = %q", w2.prompts)
	}
}

func TestGoalCommand(t *testing.T) {
	for in, want := range map[string]GoalRequest{
		"/goal ship it":   {Action: "set", Objective: "ship it"},
		" /goal Pause ":   {Action: "pause"},
		"/goal clear":     {Action: "clear"},
		"/goal\nline two": {Action: "set", Objective: "line two"},
	} {
		if got, ok := goalCommand(in); !ok || got != want {
			t.Errorf("%q = %+v %v", in, got, ok)
		}
	}
	for _, in := range []string{"/goal", "/goals x", "goal x", "/goal   "} {
		if _, ok := goalCommand(in); ok {
			t.Errorf("%q taken as a goal", in)
		}
	}
}
