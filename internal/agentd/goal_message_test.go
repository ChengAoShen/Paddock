package agentd

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
)

// A message sent now while the goal's turn runs stops that turn for the
// message, and only that: the goal was not stopped by the person, so it
// is not paused. The Stop button still pauses it.
func TestMessageDoesNotPauseGoal(t *testing.T) {
	goalTimes(t)
	goalQuiet = time.Minute // no verdict by quiet in this test
	m := fakeWith(t, map[string]string{acptest.CommandsEnv: "goal"})
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	w := watchGoal(t, m, meta.ID)
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "hold on"}); err != nil {
		t.Fatal(err)
	}
	w.until("working", func(*SessionGoal) bool {
		return strings.Contains(strings.Join(w.said, "|"), "goal: working on hold on")
	})
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "pid", Delivery: DeliverInterrupt}); err != nil {
		t.Fatal(err)
	}
	// Every goal event until the message is answered: none pauses it.
	w.until("the message answered", func(g *SessionGoal) bool {
		if g != nil && g.State != GoalRunning {
			t.Fatalf("the message changed the goal: %+v", g)
		}
		return strings.Contains(strings.Join(w.said, "|"), "pid: ")
	})
	waitStatus(t, m, meta.ID, StatusIdle)
	if g := m.get(meta.ID).Meta().Goal; g == nil || g.State != GoalRunning || g.Reason != "" {
		t.Fatalf("after the message the goal is %+v; want it running", g)
	}

	// Stop is the person stopping the goal's turn: paused, as before.
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "hold again"}); err != nil {
		t.Fatal(err)
	}
	w.until("working again", func(*SessionGoal) bool {
		return strings.Contains(strings.Join(w.said, "|"), "goal: working on hold again")
	})
	if err := m.Cancel(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	if g := w.until("stopped by the person", state(GoalPaused)); g.Reason != GoalReasonCancelled {
		t.Errorf("after Stop: %+v", g)
	}
}
