package workflow

import (
	"strings"
	"testing"
	"time"
)

// A run's permission mode reaches every agent it starts that sets none of
// its own: the loop's iterations, the review's author and reviewer, every
// pipeline stage; a member's own mode wins.
func TestRunModeReachesEveryNode(t *testing.T) {
	rt := newFakeRT()
	rt.behave = func(s, prompt string) string {
		if strings.Contains(prompt, "· review ") {
			return "VERDICT: APPROVE"
		}
		return "ok"
	}
	e := openTest(t, rt, nil)
	defer e.Close()

	r, err := e.Start(StartRequest{Dir: t.TempDir(), Goal: "g", Definition: &Definition{Kind: KindPipeline, Mode: "auto-edit",
		Pipeline: &Pipeline{Stages: []Stage{{Name: "a", Member: Member{Agent: "codex"}}, {Name: "b", Member: Member{Agent: "claude", Mode: "plan"}}, {Name: "c", Member: Member{Agent: "claude"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if r.Def.Mode != "edit" {
		t.Fatalf("the mode is not normalised: %q", r.Def.Mode)
	}
	for i, want := range []string{"edit", "plan", "edit"} {
		if got := rt.modeOf(r.Steps[i].Session); got != want {
			t.Fatalf("stage %d started in %q, want %q", i+1, got, want)
		}
	}

	r, err = e.Start(StartRequest{Workflow: KindReview, Dir: t.TempDir(), Goal: "g", Definition: &Definition{Mode: "bypass"}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if a, v := rt.modeOf(r.Steps[0].Session), rt.modeOf(r.Steps[1].Session); a != "bypass" || v != "bypass" {
		t.Fatalf("author in %q, reviewer in %q", a, v)
	}

	r, err = e.Start(StartRequest{Workflow: KindLoop, Dir: t.TempDir(), Goal: "g",
		Definition: &Definition{Mode: "ask", Loop: &Loop{Stop: StopCondition{Kind: StopCommand, Command: "false"}}}, Limits: &Limits{MaxIterations: 2}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunWaiting, 10*time.Second)
	for _, s := range r.Steps {
		if m := rt.modeOf(s.Session); m != "ask" {
			t.Fatalf("iteration %d in %q", s.N, m)
		}
	}
	_, _ = e.Stop(r.ID)

	if _, err := e.Start(StartRequest{Dir: t.TempDir(), Goal: "g", Definition: &Definition{Kind: KindSingle, Mode: "whatever"}}); err == nil {
		t.Fatal("an unknown mode should be refused")
	}
}
