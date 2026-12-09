package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/team"
)

// These tests run workflows on the real agentd and team layer with the
// fake ACP agent (internal/acp/acptest) as two "vendors", fake and fake2.

const busEnv = "PADDOCK_TEST_BUS"

func TestMain(m *testing.M) {
	if os.Getenv(busEnv) == "1" {
		if err := mcpbus.Main(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if acptest.IsAgent() {
		acptest.Main()
		return
	}
	os.Exit(m.Run())
}

type agentEnv struct {
	m      *agentd.Manager
	h      *team.Hub
	e      *Engine
	judged atomic.Int32
}

func newAgentEnv(t *testing.T) *agentEnv {
	t.Helper()
	home := t.TempDir()
	reg, err := agentd.LoadRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	fakeEnv := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		fakeEnv[k] = v
	}
	reg.Add(agentd.Agent{ID: "fake", Name: "Fake", Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv})
	reg.Add(agentd.Agent{ID: "fake2", Name: "Fake Two", Command: acptest.Command(), Args: acptest.Args(), Env: fakeEnv})
	m, err := agentd.New(agentd.Options{Home: home, Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	env := &agentEnv{m: m}
	// The gateway: the judge says CONTINUE once, then DONE.
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"claude/sonnet-9"}]}`)
		case "/v1/messages":
			var req struct {
				Model    string `json:"model"`
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			text := "CONTINUE\nThe second file is missing."
			if env.judged.Add(1) > 1 {
				text = "DONE\nAll there."
			}
			if req.Model != "claude/sonnet-9" || !strings.Contains(req.Messages[0].Content, "Goal:") {
				http.Error(w, "bad judge request", 400)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}})
		default:
			http.NotFound(w, r)
		}
	}))
	h, err := team.Attach(m, team.Options{Home: home, MCPCommand: os.Args[0], MCPArgs: []string{"-test.run=^$"}, MCPEnv: []string{busEnv + "=1"}, Gateway: gw.URL})
	if err != nil {
		t.Fatal(err)
	}
	e, err := Install(m, h, Options{Home: home, Gateway: gw.URL, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	env.h, env.e = h, e
	api := httptest.NewServer(m.Handler())
	t.Cleanup(func() {
		api.Close()
		e.Close()
		m.Close()
		h.Close()
		gw.Close()
	})
	return env
}

func script(steps ...acptest.Step) string { return acptest.Script(steps...) }

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

// A goal run makes one agent and sets the goal on it (agentd's session
// goal: the fake agent has no /goal, so Paddock's rounds); the run ends
// when the agent says the goal is met.
func TestGoalWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	goal := "Make the file.\n" + script(acptest.Step{Write: "goal.txt", Content: "x"}, acptest.Step{Say: "Made it.\nGOAL DONE"})
	r, err := env.e.Start(StartRequest{Workflow: KindGoal, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 20*time.Second)
	if len(r.Steps) != 1 || r.Steps[0].Verdict != agentd.GoalDone || r.Reason != "goal met" {
		t.Fatalf("run %+v", r)
	}
	meta, _ := env.m.Session(r.Steps[0].Session)
	if meta.Goal == nil || meta.Goal.State != agentd.GoalDone || !exists(meta.Dir, "goal.txt") {
		t.Fatalf("goal %+v in %s", meta.Goal, meta.Dir)
	}
}

// A rule that hands a place's finished work to another place: when A's
// turn ends, B is told A's result and the rule's note; Run now on a task
// for a place prompts the place itself and leaves it running.
func TestPlaceRulesWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	ctx := context.Background()
	a, err := env.h.CreateTeam(ctx, team.CreateTeamRequest{Title: "A", Dir: repo, Lead: team.MemberSpec{Agent: "fake"}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := env.h.CreateTeam(ctx, team.CreateTeamRequest{Title: "B", Dir: repo, Lead: team.MemberSpec{Agent: "fake2"}})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := env.e.SaveRule(Rule{Name: "A to B", When: When{Kind: WhenDone, Place: a.Lead}, Where: Where{Place: b.Lead},
		What: What{Do: DoHandoff, Text: "Check what A did."}})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // the rule is watching A
	if err := env.m.Prompt(ctx, a.Lead, agentd.PromptRequest{Text: "Write it.\n" + script(acptest.Step{Say: "A wrote parser.go"})}); err != nil {
		t.Fatal(err)
	}
	var runs []*Run
	waitUntil(t, "B's run", 20*time.Second, func() bool {
		runs, _ = env.e.RuleRuns(rule.ID, 0)
		return len(runs) == 1 && runs[0].Status == RunDone
	})
	r := runs[0]
	if r.Steps[0].Session != b.Lead || r.Team != b.ID || !strings.Contains(r.Goal, "A wrote parser.go") || !strings.Contains(r.Goal, "Check what A did.") {
		t.Fatalf("run %+v", r)
	}
	if meta, _ := env.m.Session(b.Lead); ended(meta.Status) {
		t.Fatal("the rule stopped place B")
	}
	// B's turn ending does not fire A's rule again (it watches A).
	time.Sleep(300 * time.Millisecond)
	if runs, _ = env.e.RuleRuns(rule.ID, 0); len(runs) != 1 {
		t.Fatalf("%d runs", len(runs))
	}

	// A task for a place, run now.
	task, err := env.e.SaveRule(Rule{When: When{Kind: WhenSchedule, Cron: "0 9 * * *"}, Where: Where{Place: a.Lead}, What: What{Text: "Morning check."}})
	if err != nil {
		t.Fatal(err)
	}
	r, err = env.e.RunRule(task.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 20*time.Second)
	if r.Steps[0].Session != a.Lead {
		t.Fatalf("task went to %s", r.Steps[0].Session)
	}
	if meta, _ := env.m.Session(a.Lead); ended(meta.Status) {
		t.Fatal("the rule stopped place A")
	}
}

func TestReviewLoopWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	rv := &Review{Author: Member{Agent: "fake"}, Reviewer: Member{Agent: "fake2"},
		AuthorPrompt: "{{feedback}}" + script(acptest.Step{Write: "r{{round}}.txt", Content: "x"}),
		// The reviewer sees the author's files (it shares the worktree):
		// changes until round 2's file is there.
		ReviewerPrompt: script(acptest.Step{Say: "Needs work.\nVERDICT: CHANGES", Unless: "r2.txt"}, acptest.Step{Say: "VERDICT: APPROVE", If: "r2.txt"})}
	r, err := env.e.Start(StartRequest{Workflow: KindReview, Dir: repo, Goal: "add r files", Definition: &Definition{Review: rv}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 60*time.Second)
	if r.Iteration != 2 || len(r.Steps) != 4 || r.Steps[1].Verdict != "changes" || r.Steps[3].Verdict != "approve" {
		t.Fatalf("review: iteration %d, steps %+v", r.Iteration, r.Steps)
	}
	db := env.h.Store()
	author, _ := db.Session(r.Steps[0].Session)
	reviewer, _ := db.Session(r.Steps[1].Session)
	if author.Agent != "fake" || reviewer.Agent != "fake2" || reviewer.Parent != author.ID || reviewer.Team != r.Team || r.Steps[2].Session != author.ID {
		t.Fatalf("author %+v reviewer %+v", author, reviewer)
	}
	// Round 2's prompt carried the review.
	msgs, _ := db.History(author.ID)
	found := false
	for _, m := range msgs {
		if m.Role == "user" && strings.Contains(m.Text(), "Needs work.") {
			found = true
		}
	}
	if !found {
		t.Fatal("the author never got the review")
	}

	// Caps: a reviewer that never approves stops at max rounds and asks.
	rv2 := *rv
	rv2.ReviewerPrompt = script(acptest.Step{Say: "VERDICT: CHANGES"})
	rv2.MaxRounds = 2
	r, err = env.e.Start(StartRequest{Workflow: KindReview, Dir: initRepo(t), Goal: "never good", Definition: &Definition{Review: &rv2}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunWaiting, 60*time.Second)
	if r.Iteration != 2 || len(r.Steps) != 4 || r.Approval == "" {
		t.Fatalf("capped review: iteration %d, %d steps", r.Iteration, len(r.Steps))
	}
	waitUntil(t, "limit item in agentd's queue", 10*time.Second, func() bool { return len(env.m.Approvals()) == 1 })
	r, _ = env.e.Answer(r.Approval, AnswerRequest{Decision: "stop"})
	if r.Status != RunStopped || len(env.m.Approvals()) != 0 {
		t.Fatalf("status %s, agentd queue %+v", r.Status, env.m.Approvals())
	}
}

func TestPipelineWithAgents(t *testing.T) {
	// Everything (agents, team layer, engine) stops: goroutines return
	// to the baseline. The check runs after the env's cleanup.
	t.Cleanup(goroutineBaseline(t))
	env := newAgentEnv(t)
	repo := initRepo(t)
	stage := func(name, agent string) Stage {
		return Stage{Name: name, Member: Member{Agent: agent}, Prompt: "Do the " + name + ".\n" + script(acptest.Step{Write: name + ".txt", Content: name})}
	}
	r, err := env.e.Start(StartRequest{Workflow: KindPipeline, Dir: repo, Goal: "ship it", Definition: &Definition{Pipeline: &Pipeline{Stages: []Stage{
		stage("plan", "fake"), stage("implement", "fake2"), stage("test", "fake"),
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 60*time.Second)
	if len(r.Steps) != 3 || r.Reason != "all stages done" {
		t.Fatalf("pipeline: %+v", r)
	}
	db := env.h.Store()
	for i, s := range r.Steps {
		row, _ := db.Session(s.Session)
		want := []string{"fake", "fake2", "fake"}[i]
		if row.Agent != want {
			t.Fatalf("stage %d ran %s, want %s", i+1, row.Agent, want)
		}
		if i > 0 && row.Parent != r.Steps[i-1].Session {
			t.Fatalf("stage %d was not handed off from stage %d", i+1, i)
		}
	}
	meta, _ := env.m.Session(r.Steps[2].Session)
	for _, f := range []string{"plan.txt", "implement.txt", "test.txt"} {
		if !exists(meta.Dir, f) {
			t.Fatalf("%s missing in the last stage's worktree", f)
		}
	}
	// Earlier stages were stopped once handed off.
	if m0, _ := env.m.Session(r.Steps[0].Session); m0.Status != agentd.StatusStopped {
		t.Fatalf("stage 1 still %s", m0.Status)
	}
}

func TestTeamTemplatesWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	// single: the run ends when the lead reports done.
	goal := "Do it.\n" + script(acptest.Step{Write: "out.txt", Content: "x"},
		acptest.Step{Tool: "report", Args: json.RawMessage(`{"status":"done","summary":"single done"}`)})
	r, err := env.e.Start(StartRequest{Workflow: KindSingle, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 30*time.Second)
	if r.Team == "" || len(r.Steps) != 1 || r.Steps[0].Summary != "single done" {
		t.Fatalf("single: %+v", r.Steps)
	}
	tm, _ := env.h.Store().Team(r.Team)
	if tm.Template != KindSingle || tm.Status != "done" {
		t.Fatalf("team %+v", tm)
	}
	// single whose agent never reports (nothing asks it to): its turn
	// ending ends the run, with what it said.
	goal = "Do it quietly.\n" + script(acptest.Step{Write: "quiet.txt", Content: "x"}, acptest.Step{Say: "wrote quiet.txt"})
	r, err = env.e.Start(StartRequest{Workflow: KindSingle, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 30*time.Second)
	if len(r.Steps) != 1 || !strings.Contains(r.Steps[0].Summary, "wrote quiet.txt") {
		t.Fatalf("quiet single: %+v", r.Steps)
	}
	// versions: delegated to the team template (two workers, lead picks).
	goal = "Pick.\n" + script(acptest.Step{Tool: "report", Args: json.RawMessage(`{"status":"done","summary":"picked"}`)})
	r, err = env.e.Start(StartRequest{Workflow: KindVersions, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"},
		Workers: []Member{{Agent: "fake"}, {Agent: "fake2"}}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 30*time.Second)
	members, _ := env.h.Store().TeamSessions(r.Team)
	if len(members) < 3 {
		t.Fatalf("versions team has %d members", len(members))
	}
}

