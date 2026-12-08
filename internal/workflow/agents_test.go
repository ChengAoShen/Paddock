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
	"slices"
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

func TestLoopWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	// Each iteration writes iter-N.txt; done when iter-3.txt exists.
	goal := "Make three files.\n" + script(acptest.Step{Write: "iter-{{iteration}}.txt", Content: "x"})
	r, err := env.e.Start(StartRequest{Workflow: KindLoop, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"},
		Loop: &Loop{Stop: StopCondition{Kind: StopCommand, Command: "test -f iter-3.txt"}}, Limits: Limits{MaxIterations: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 20*time.Second)
	if r.Iteration != 3 || len(r.Steps) != 3 || r.Reason != "stop condition met" {
		t.Fatalf("run: iteration %d, %d steps, %q", r.Iteration, len(r.Steps), r.Reason)
	}
	db := env.h.Store()
	for i, s := range r.Steps {
		row, err := db.Session(s.Session)
		if err != nil {
			t.Fatal(err)
		}
		if row.Team != r.Team {
			t.Fatalf("iteration %d is in team %s, not %s", i+1, row.Team, r.Team)
		}
		if i > 0 && row.Parent != r.Steps[i-1].Session {
			t.Fatalf("iteration %d's parent is %s, want iteration %d (%s)", i+1, row.Parent, i, r.Steps[i-1].Session)
		}
		// The conversation is called after its iteration, not "… (fork)".
		if meta, _ := env.m.Session(s.Session); i > 0 && meta.Title != fmt.Sprintf("%s · iteration %d", r.Name, i+1) {
			t.Fatalf("iteration %d is titled %q", i+1, meta.Title)
		}
	}
	// The last iteration continued from the earlier ones' files.
	last := env.m
	meta, _ := last.Session(r.Steps[2].Session)
	for _, f := range []string{"iter-1.txt", "iter-2.txt", "iter-3.txt"} {
		if !exists(meta.Dir, f) {
			t.Fatalf("%s missing in the last iteration's worktree %s", f, meta.Dir)
		}
	}
	if r.Steps[0].Verdict != "not_met" || r.Steps[2].Verdict != "met" {
		t.Fatalf("verdicts %s / %s", r.Steps[0].Verdict, r.Steps[2].Verdict)
	}
	// The team carries the workflow tag; its lead is the newest node.
	tm, _ := db.Team(r.Team)
	var set struct {
		Workflow Tag `json:"workflow"`
	}
	json.Unmarshal(tm.Settings, &set)
	if set.Workflow.Run != r.ID || !slices.Equal(set.Workflow.Badges, Badges{BadgeLoop}) || set.Workflow.Status != RunDone || tm.Lead != r.Steps[2].Session {
		t.Fatalf("team %+v / tag %+v", tm, set.Workflow)
	}
}

func TestLoopLimitApprovalWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	goal := "Go on.\n" + script(acptest.Step{Write: "iter-{{iteration}}.txt", Content: "x"})
	r, err := env.e.Start(StartRequest{Workflow: KindLoop, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"},
		Loop: &Loop{Stop: StopCondition{Kind: StopTests, Command: "test -f iter-3.txt"}}, Limits: Limits{MaxIterations: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunWaiting, 60*time.Second)
	ap := env.e.Approvals()
	if len(ap) != 1 || ap[0].Limit != "iterations" || r.Iteration != 2 {
		t.Fatalf("approvals %+v, iteration %d", ap, r.Iteration)
	}
	// The item is in agentd's queue as workflow_limit; rules and bypass
	// may not answer it, a person (one, or a batch naming the type) may.
	waitUntil(t, "limit item in agentd's queue", 10*time.Second, func() bool { return len(env.m.Approvals()) == 1 })
	q := env.m.Approvals()
	if len(q) != 1 || q[0].ID != ap[0].ID || q[0].Type != agentd.ApprovalWorkflowLimit || len(q[0].Options) != 2 {
		t.Fatalf("agentd queue %+v", q)
	}
	ctx := context.Background()
	if err := env.m.AnswerWith(ctx, q[0].ID, agentd.AnswerRequest{Decision: "allow", By: "bypass"}); err == nil {
		t.Fatal("bypass answered a limit item")
	}
	if res, _ := env.m.AnswerBatch(ctx, agentd.BatchRequest{Select: &agentd.Selector{All: true}, AnswerRequest: agentd.AnswerRequest{Decision: "allow"}}); len(res.Answered) != 0 {
		t.Fatalf("batch without type answered %v", res.Answered)
	}
	if err := env.m.AnswerWith(ctx, q[0].ID, agentd.AnswerRequest{Decision: "allow"}); err != nil {
		t.Fatal(err)
	}
	if len(env.e.Approvals()) != 0 || len(env.m.Approvals()) != 0 {
		t.Fatal("item still pending")
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 60*time.Second)
	if r.Iteration != 3 {
		t.Fatalf("iteration %d", r.Iteration)
	}
}

func TestLoopReportAndJudgeWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	// The agent's own report ends the loop (in iteration 2).
	goal := "Finish.\n" + script(acptest.Step{Write: "x{{iteration}}", Content: "x"},
		acptest.Step{Tool: "report", Args: json.RawMessage(`{"status":"done","summary":"all finished"}`), If: "x2"})
	r, err := env.e.Start(StartRequest{Workflow: KindLoop, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"},
		Loop: &Loop{Stop: StopCondition{Kind: StopReport}}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 60*time.Second)
	if r.Iteration != 2 || r.Steps[1].Summary != "all finished" {
		t.Fatalf("report loop: iteration %d, %+v", r.Iteration, r.Steps)
	}
	// A judge model through the gateway (CONTINUE, then DONE).
	goal = "Write two files.\n" + script(acptest.Step{Write: "j{{iteration}}", Content: "x"})
	r, err = env.e.Start(StartRequest{Workflow: KindLoop, Dir: repo, Goal: goal, Definition: &Definition{Lead: Member{Agent: "fake"},
		Loop: &Loop{Stop: StopCondition{Kind: StopJudge, Criteria: "both files exist"}}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, env.e, r.ID, RunDone, 60*time.Second)
	if r.Iteration != 2 || !strings.Contains(r.Steps[0].Summary, "CONTINUE") || !strings.Contains(r.Steps[1].Summary, "DONE") {
		t.Fatalf("judge loop: iteration %d, %+v", r.Iteration, r.Steps)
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

// A deploy watch's helper is named after the event, not after the first
// line of its task (the step marker).
func TestWatchHelperTitleWithAgents(t *testing.T) {
	env := newAgentEnv(t)
	repo := initRepo(t)
	r, err := env.e.Start(StartRequest{Dir: repo, Goal: "keep it up", Title: "Deploy watch", Definition: &Definition{Kind: KindWatch, Lead: Member{Agent: "fake"},
		Watch: &Watch{Source: WatchDeploy, Command: "exit 3"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a helper", 20*time.Second, func() bool {
		r = runStatus(t, env.e, r.ID)
		return len(r.Steps) == 1 && r.Steps[0].Status == StepDone
	})
	want := "Deploy watch · the deploy check exited 3"
	meta, _ := env.m.Session(r.Steps[0].Session)
	row, _ := env.h.Store().Session(r.Steps[0].Session)
	// The store's copy may still hold the creation title (the Hub copies
	// agentd's meta from its creation event): never the marker.
	if meta.Title != want || row.Title != want && (strings.Contains(row.Title, "[Paddock") || !strings.Contains(row.Title, "You were started by a watch")) {
		t.Fatalf("helper titled %q / %q, want %q", meta.Title, row.Title, want)
	}
	if _, err := env.e.Stop(r.ID); err != nil {
		t.Fatal(err)
	}
}
