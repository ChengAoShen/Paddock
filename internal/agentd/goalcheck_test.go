package agentd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/checkcmd"
)

// A goal with a check is done only when the check exits 0 after the agent
// says GOAL DONE. Paddock's rounds: a failing check's last lines go with
// the next round, until the rounds run out (paused as check); a resume
// gives more, and the check passing makes it done.
func TestGoalCheckPaddockRounds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check is a sh command line")
	}
	goalTimes(t)
	m := newManager(t)
	ctx := context.Background()
	dir := t.TempDir()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	w := watchGoal(t, m, meta.ID)
	// The fake says the prompt back: its last line, the objective, is the
	// verdict.
	check := "test -f ok.txt || { echo checking; echo missing ok.txt; exit 3; }"
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "GOAL DONE", MaxRounds: 2, Check: check}); err != nil {
		t.Fatal(err)
	}
	g := w.until("the check failed every round", state(GoalPaused))
	if g.Reason != GoalReasonCheck || g.Round != 2 || g.Checks != 2 || g.Checking || g.Note != "missing ok.txt" || g.Check != check {
		t.Errorf("after the rounds: %+v", g)
	}
	if len(w.prompts) != 2 || !strings.HasPrefix(w.prompts[0], goalMark) || !strings.Contains(w.prompts[0], "Paddock runs `"+check+"`") ||
		strings.Contains(w.prompts[0], "Paddock ran") || !strings.Contains(w.prompts[1], "exited 3; the goal is not met yet. Its last lines:\n```\nchecking\nmissing ok.txt\n```") ||
		!strings.HasSuffix(w.prompts[1], "Goal:\nGOAL DONE") {
		t.Errorf("prompts %q", w.prompts)
	}
	if err := os.WriteFile(filepath.Join(dir, "ok.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "resume"}); err != nil {
		t.Fatal(err)
	}
	g = w.until("the check passed", state(GoalDone))
	if g.Round != 3 || g.Checking || g.Ended.IsZero() || g.Reason != "" {
		t.Errorf("done: %+v", g)
	}
}

// A program's own goal with a check: the program's done (its verdict line,
// or its reported complete) runs the check; a failing check sets the goal
// again with its lines, up to the rounds, then pauses; a passing one makes
// it done.
func TestGoalCheckProgram(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check is a sh command line")
	}
	goalTimes(t)
	m := fakeWith(t, map[string]string{acptest.CommandsEnv: "goal"})
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	w := watchGoal(t, m, meta.ID)
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "done soon", MaxRounds: 2, Check: "echo not yet; exit 1"}); err != nil {
		t.Fatal(err)
	}
	g := w.until("the check failed twice", state(GoalPaused))
	if g.By != GoalByProgram || g.Reason != GoalReasonCheck || g.Checks != 2 || g.Note != "not yet" {
		t.Errorf("after the checks: %+v", g)
	}
	if len(w.prompts) != 2 || !strings.HasPrefix(w.prompts[1], "/goal done soon\n\n"+goalNote+"\n\nAfter you say GOAL DONE, Paddock runs `echo not yet; exit 1`") ||
		!strings.Contains(w.prompts[1], "Its last lines:\n```\nnot yet\n```") {
		t.Errorf("prompts %q", w.prompts)
	}
	// Said done, checked: done.
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "done now", Check: "true"}); err != nil {
		t.Fatal(err)
	}
	g = w.until("said done and checked", func(g *SessionGoal) bool { return g.Objective == "done now" && g.State == GoalDone })
	if g.Checks != 0 || g.Checking || g.Ended.IsZero() {
		t.Errorf("said done: %+v", g)
	}
	// Reported complete, checked: done.
	if err := m.Goal(ctx, meta.ID, GoalRequest{Action: "set", Objective: "report back", Check: "true"}); err != nil {
		t.Fatal(err)
	}
	g = w.until("reported and checked", func(g *SessionGoal) bool { return g.Objective == "report back" && g.State == GoalDone })
	if g.TokensUsed != 42 || g.Checking {
		t.Errorf("reported: %+v", g)
	}
}

// The check is bounded: one that runs too long fails as having run out of
// time, and the agent is given only the end of a long output.
func TestGoalCheckBounds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the check is a sh command line")
	}
	old := goalCheckTimeout
	t.Cleanup(func() { goalCheckTimeout = old })
	goalCheckTimeout = 300 * time.Millisecond
	start := time.Now()
	_, _, err := checkcmd.Run(context.Background(), t.TempDir(), "sleep 20", goalCheckTimeout)
	if err == nil || !strings.Contains(err.Error(), "timed out") || time.Since(start) > 8*time.Second {
		t.Errorf("slow check: %v after %s", err, time.Since(start))
	}
	out, code, err := checkcmd.Run(context.Background(), t.TempDir(), "seq 1 100; exit 2", goalCheckTimeout)
	if err != nil || code != 2 {
		t.Fatalf("exit: %d %v", code, err)
	}
	forAgent, note := checkFailed("make test", out, code, nil)
	if note != "100" || !strings.Contains(forAgent, "```\n…\n71\n") || strings.Contains(forAgent, "\n70\n") {
		t.Errorf("note %q, for the agent %q", note, forAgent)
	}
}
