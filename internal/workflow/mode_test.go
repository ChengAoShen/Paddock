package workflow

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

	r, err = e.Start(StartRequest{Workflow: KindGoal, Dir: t.TempDir(), Goal: "g", Definition: &Definition{Mode: "ask"}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 10*time.Second)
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

// A run whose agent waits on a person says so: the run, the run list, the
// board and the HTTP API carry the approval items of its sessions and of
// its team (workers), not other runs'; a run that is over asks nothing.
func TestRunShowsWhatItsAgentsAsk(t *testing.T) {
	rt := newFakeRT()
	rt.hold = make(chan struct{})
	e := openTest(t, rt, nil)
	defer e.Close()
	r, err := e.Start(StartRequest{Workflow: KindSingle, Dir: t.TempDir(), Goal: "g"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "first step", 2*time.Second, func() bool { return len(runStatus(t, e, r.ID).Steps) == 1 })
	r = runStatus(t, e, r.ID)
	if len(r.Asking) != 0 {
		t.Fatalf("asking %+v before anything asked", r.Asking)
	}
	sess := r.Steps[0].Session
	rt.mu.Lock()
	rt.team["worker"] = r.Team
	rt.team["other"] = "t-other"
	rt.mu.Unlock()
	rt.setAsks(Ask{ID: "a1", Session: sess, Type: "permission", Kind: "edit", Title: "Edit files"},
		Ask{ID: "a2", Session: "worker", Type: "permission", Kind: "execute", Title: "go test ./..."},
		Ask{ID: "a3", Session: "other", Type: "permission", Kind: "edit", Title: "not this run's"})
	ids := func(as []Ask) string {
		var s []string
		for _, a := range as {
			s = append(s, a.ID)
		}
		return strings.Join(s, ",")
	}
	if got := ids(runStatus(t, e, r.ID).Asking); got != "a1,a2" {
		t.Fatalf("run asking %q", got)
	}
	runs, _ := e.Runs(RunFilter{})
	if got := ids(runs[0].Asking); got != "a1,a2" {
		t.Fatalf("runs asking %q", got)
	}
	b, _ := e.Board()
	if got := ids(b.Runs[0].Asking); got != "a1,a2" {
		t.Fatalf("board asking %q", got)
	}
	srv := httptest.NewServer(routes(e))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/workflows/runs/" + r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Asking []Ask `json:"asking"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&wire)
	resp.Body.Close()
	if got := ids(wire.Asking); got != "a1,a2" {
		t.Fatalf("API asking %q", got)
	}
	if _, err := e.Stop(r.ID); err != nil {
		t.Fatal(err)
	}
	if a := runStatus(t, e, r.ID).Asking; len(a) != 0 {
		t.Fatalf("a stopped run asks %+v", a)
	}
}

// Stopping a run in the middle of a step ends the step too: no step of a
// run that is over is left running.
func TestStopEndsTheRunningStep(t *testing.T) {
	rt := newFakeRT()
	rt.hold = make(chan struct{})
	e := openTest(t, rt, nil)
	defer e.Close()
	r, err := e.Start(StartRequest{Workflow: KindSingle, Dir: t.TempDir(), Goal: "g"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "first step", 2*time.Second, func() bool { return len(runStatus(t, e, r.ID).Steps) == 1 })
	r, err = e.Stop(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if s := r.Steps[0]; r.Status != RunStopped || s.Status != StepStopped || s.Ended == nil {
		t.Fatalf("run %s, step %+v", r.Status, s)
	}
}

// A run of a built-in workflow is named after its goal, not "Loop until
// done"; a saved workflow's name, a name given at the start and a title
// still win.
func TestRunNames(t *testing.T) {
	e := openTest(t, newFakeRT(), nil)
	defer e.Close()
	saved, err := e.SaveWorkflow(Definition{Name: "Nightly deps", Kind: KindSingle})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		req  StartRequest
		want string
	}{
		{StartRequest{Workflow: KindGoal, Goal: "make the tests pass"}, "make the tests pass"},
		{StartRequest{Workflow: KindGoal, Goal: "g", Definition: &Definition{Name: "Fixer"}}, "Fixer"},
		{StartRequest{Workflow: KindGoal, Goal: "g", Title: "My title"}, "My title"},
		{StartRequest{Workflow: saved.ID, Goal: "update them"}, "Nightly deps"},
	} {
		c.req.Dir = t.TempDir()
		r, err := e.Start(c.req)
		if err != nil {
			t.Fatal(err)
		}
		if r.Name != c.want {
			t.Fatalf("%+v: named %q, want %q", c.req, r.Name, c.want)
		}
		_, _ = e.Stop(r.ID)
	}
}

// A team run (single, lead + workers, versions; what schedules and
// triggers start by default) whose lead was mid-turn when agentd stopped
// tells its lead to carry on when agentd starts again: its turn ended
// with agentd and nothing else would prompt it.
func TestTeamRunContinuesAfterRestart(t *testing.T) {
	home := t.TempDir()
	rt := newFakeRT()
	rt.hold = make(chan struct{})
	e, err := Open(Options{Home: home, Runtime: rt, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(StartRequest{Workflow: KindSingle, Dir: t.TempDir(), Goal: "write hello.txt"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the lead", time.Second, func() bool { return len(runStatus(t, e, r.ID).Steps) == 1 })
	lead := runStatus(t, e, r.ID).Steps[0].Session
	e.Close()
	rt.mu.Lock()
	rt.hold = make(chan struct{}) // the reopened run waits on its team again
	rt.mu.Unlock()
	e, err = Open(Options{Home: home, Runtime: rt, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	waitUntil(t, "the lead told to carry on", 2*time.Second, func() bool { return len(rt.promptsOf(lead)) == 2 })
	if p := rt.promptsOf(lead)[1]; !strings.Contains(p, "· continue 2]") || !strings.Contains(p, "Carry on with the task") {
		t.Fatalf("continue prompt %q", p)
	}
	close(rt.hold)
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if len(r.Steps) != 2 || r.Steps[0].Verdict != "interrupted" || r.Steps[1].Status != StepDone {
		t.Fatalf("steps %+v", r.Steps)
	}
}

// A rule's run is told what fired it when the text (as the app writes
// it: the person's prompt) does not place the event itself.
func TestRuleRunToldItsEvent(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	x, err := e.SaveRule(Rule{When: When{Kind: WhenWebhook}, Where: Where{Dir: t.TempDir()}, What: What{Text: "Summarise the deploy."}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.fire(x.ID, map[string]any{"kind": "webhook", "payload": map[string]any{"service": "api"}}, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	p := rt.promptsOf(r.Steps[0].Session)[0]
	if !strings.HasPrefix(p, "Summarise the deploy.\n\nWhat started this (a webhook rule): {") || !strings.Contains(p, `"service":"api"`) {
		t.Fatalf("prompt %q", p)
	}
}

// A deploy watch rule runs its check command in the project, as the
// person would: a relative path in it is the project's. When it passes
// the rule turns itself off having started nothing.
func TestWatchDeployChecksInTheProject(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "deployed"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	x, err := e.SaveRule(Rule{When: When{Kind: WhenWatch, Source: WatchDeploy, Command: "test -f deployed"}, Where: Where{Dir: dir}, What: What{Text: "fix the deploy"}})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the rule ends", 5*time.Second, func() bool {
		x, _ = e.RuleByID(x.ID)
		return x.Disabled
	})
	if runs, _ := e.RuleRuns(x.ID, 0); x.Ended != "deploy succeeded" || len(runs) != 0 {
		t.Fatalf("watch ended %q after %d runs", x.Ended, len(runs))
	}
}

// A run that nobody started (a rule's) stops its agents when it ends;
// one the person started keeps its agent to talk to.
func TestUnattendedRunStopsItsAgents(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	x, err := e.SaveRule(Rule{When: When{Kind: WhenWebhook}, Where: Where{Dir: t.TempDir()}, What: What{Text: "g"}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.RunRule(x.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if !rt.isStopped(r.Steps[0].Session) {
		t.Fatal("the rule's agent was left running")
	}
	r, err = e.Start(StartRequest{Workflow: KindSingle, Dir: t.TempDir(), Goal: "g"})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if rt.isStopped(r.Steps[0].Session) {
		t.Fatal("the person's agent was stopped")
	}
}

func routes(e *Engine) http.Handler {
	mux := http.NewServeMux()
	e.Routes(mux)
	return mux
}
