package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestScheduleTimerAndNextRun(t *testing.T) {
	check := goroutineBaseline(t)
	defer check()
	clk := newFakeClock(at(t, "America/New_York", "2026-12-07 08:58"))
	rt := newFakeRT()
	e := openTest(t, rt, clk)
	defer e.Close()
	dir := t.TempDir()
	s, err := e.SaveSchedule(Schedule{Name: "morning", Cron: "0 9 * * *", TZ: "America/New_York", Workflow: KindSingle, Dir: dir, Goal: "update deps"})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.NextRun.UTC().Format(time.RFC3339); got != "2026-12-07T14:00:00Z" {
		t.Fatalf("next run %s", got)
	}
	// One timer, for the next due run.
	waitUntil(t, "timer armed", time.Second, func() bool { return !e.Armed().IsZero() })
	if got := e.Armed().Sub(clk.Now()); got != 2*time.Minute {
		t.Fatalf("timer armed in %s, want 2m", got)
	}
	if n := clk.Armed(); n != 1 {
		t.Fatalf("%d timers armed, want 1", n)
	}
	clk.Advance(2 * time.Minute)
	waitUntil(t, "scheduled run", 2*time.Second, func() bool {
		runs, _ := e.Runs(RunFilter{Schedule: s.ID})
		return len(runs) == 1 && runs[0].Status == RunDone
	})
	runs, _ := e.Runs(RunFilter{Schedule: s.ID})
	if !runs[0].Badges.Has(BadgeSchedule) || runs[0].Team == "" {
		t.Fatalf("run %+v", runs[0])
	}
	if tag := rt.tagOf(runs[0].Team); tag.Schedule != s.ID {
		t.Fatalf("team tag %+v", tag)
	}
	waitUntil(t, "next run moved", time.Second, func() bool {
		s, _ = e.ScheduleByID(s.ID)
		return s.NextRun.UTC().Format(time.RFC3339) == "2026-12-08T14:00:00Z" && s.Runs == 1
	})
	// Run now keeps the timetable; pausing disarms the timer.
	if _, err := e.RunSchedule(s.ID); err != nil {
		t.Fatal(err)
	}
	if s, _ = e.SetSchedulePaused(s.ID, true); !s.Paused {
		t.Fatal("not paused")
	}
	waitUntil(t, "timer disarmed", time.Second, func() bool { return e.Armed().IsZero() })
	if err := e.DeleteSchedule(s.ID); err != nil {
		t.Fatal(err)
	}
	runs, _ = e.Runs(RunFilter{Schedule: s.ID})
	if len(runs) != 2 {
		t.Fatalf("%d runs in the history", len(runs))
	}
}

func TestScheduleMissedRuns(t *testing.T) {
	for _, tc := range []struct {
		missed string
		runs   int
	}{{MissedSkip, 0}, {MissedOnce, 1}, {MissedAll, 4}} {
		t.Run(tc.missed, func(t *testing.T) {
			clk := newFakeClock(at(t, "UTC", "2026-12-07 08:00"))
			rt := newFakeRT()
			e := openTest(t, rt, clk)
			defer e.Close()
			s, err := e.SaveSchedule(Schedule{Cron: "0 9 * * *", TZ: "UTC", Dir: t.TempDir(), Goal: "nightly", Missed: tc.missed, Overlap: "allow"})
			if err != nil {
				t.Fatal(err)
			}
			waitUntil(t, "armed", time.Second, func() bool { return !e.Armed().IsZero() })
			// The machine sleeps for three days: the capped timer fires
			// late, after 9:00 passed four times (7th to 10th).
			clk.Advance(3*24*time.Hour + 2*time.Hour)
			waitUntil(t, "tick", 2*time.Second, func() bool {
				s, _ = e.ScheduleByID(s.ID)
				return s.NextRun.Format("2006-01-02 15:04") == "2026-12-11 09:00"
			})
			waitUntil(t, "runs", 2*time.Second, func() bool {
				runs, _ := e.Runs(RunFilter{Schedule: s.ID})
				return len(runs) == tc.runs
			})
			time.Sleep(50 * time.Millisecond)
			runs, _ := e.Runs(RunFilter{Schedule: s.ID})
			if len(runs) != tc.runs || s.Skipped != 4-tc.runs {
				t.Fatalf("%s: %d runs, %d skipped", tc.missed, len(runs), s.Skipped)
			}
		})
	}
}

func TestScheduleSurvivesRestart(t *testing.T) {
	home := t.TempDir()
	clk := newFakeClock(at(t, "UTC", "2026-12-07 08:00"))
	rt := newFakeRT()
	e, err := Open(Options{Home: home, Runtime: rt, Clock: clk, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := e.SaveSchedule(Schedule{Cron: "0 9 * * *", TZ: "UTC", Dir: t.TempDir(), Goal: "x", Missed: MissedOnce})
	e.Close()
	// agentd was down over 9:00; at the next start the catch-up run goes.
	clk.Advance(5 * time.Hour)
	e, err = Open(Options{Home: home, Runtime: rt, Clock: clk, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	waitUntil(t, "catch-up run", 2*time.Second, func() bool {
		runs, _ := e.Runs(RunFilter{Schedule: s.ID})
		return len(runs) == 1
	})
}

// A loop whose condition never holds hits max iterations, pauses with an
// approval item; continue raises the limit; stop ends it.
func TestLimitApprovalContinue(t *testing.T) {
	check := goroutineBaseline(t)
	defer check()
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	dir := t.TempDir()
	r, err := e.Start(StartRequest{Workflow: KindLoop, Dir: dir, Goal: "never done",
		Definition: &Definition{Loop: &Loop{Stop: StopCondition{Kind: StopCommand, Command: "exit 1"}}, Limits: Limits{MaxIterations: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunWaiting, 5*time.Second)
	if r.Iteration != 2 || len(r.Steps) != 2 || r.Approval == "" {
		t.Fatalf("run %+v", r)
	}
	for _, s := range r.Steps {
		if s.Verdict != "not_met" || !strings.Contains(s.Summary, "exited 1") {
			t.Fatalf("step %+v", s)
		}
	}
	// Iteration 2 continued from iteration 1 (a child node).
	if rt.parentOf(r.Steps[1].Session) != r.Steps[0].Session {
		t.Fatalf("iteration 2 is not a child of iteration 1")
	}
	ap := e.Approvals()
	if len(ap) != 1 || ap[0].Limit != "iterations" || ap[0].Run != r.ID {
		t.Fatalf("approvals %+v", ap)
	}
	r, err = e.Answer(ap[0].ID, AnswerRequest{Decision: "continue", AddIterations: 1})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunWaiting, 5*time.Second)
	if r.Iteration != 3 || r.Limits.MaxIterations != 3 {
		t.Fatalf("after continue: iteration %d, limit %d", r.Iteration, r.Limits.MaxIterations)
	}
	ap = e.Approvals()
	if len(ap) != 1 {
		t.Fatalf("approvals %+v", ap)
	}
	r, err = e.Answer(ap[0].ID, AnswerRequest{Decision: "stop"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != RunStopped || len(e.Approvals()) != 0 {
		t.Fatalf("after stop: %s, %d approvals", r.Status, len(e.Approvals()))
	}
	if !rt.isStopped(r.Steps[2].Session) {
		t.Fatal("the last iteration's session was not stopped")
	}
}

func TestCostAndDurationLimits(t *testing.T) {
	rt := newFakeRT()
	rt.turnCost = 0.4
	e := openTest(t, rt, nil)
	defer e.Close()
	r, err := e.Start(StartRequest{Workflow: KindLoop, Dir: t.TempDir(), Goal: "g",
		Definition: &Definition{Loop: &Loop{Stop: StopCondition{Kind: StopCommand, Command: "false"}}, Limits: Limits{MaxIterations: 50, MaxCost: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunWaiting, 5*time.Second)
	if r.Iteration != 3 || !strings.Contains(r.Reason, "cost") {
		t.Fatalf("cost limit: iteration %d, reason %q", r.Iteration, r.Reason)
	}
	ap := e.Approvals()[0]
	r, _ = e.Answer(ap.ID, AnswerRequest{Decision: "continue", AddCost: 0.5})
	r = waitStatus(t, e, r.ID, RunWaiting, 5*time.Second)
	// 1.2 spent + 0.5 more: iterations 4 and 5 (2.0 ≥ 1.7).
	if r.Iteration != 5 || r.Limits.MaxCost < 1.69 || r.Limits.MaxCost > 1.71 {
		t.Fatalf("after raising the budget: iteration %d, max %.2f", r.Iteration, r.Limits.MaxCost)
	}
	e.Stop(r.ID)

	// Duration: a turn that never ends is cancelled when time is up.
	clk := newFakeClock(time.Now())
	rt2 := newFakeRT()
	rt2.hold = make(chan struct{})
	e2 := openTest(t, rt2, clk)
	defer e2.Close()
	r, err = e2.Start(StartRequest{Workflow: KindLoop, Dir: t.TempDir(), Goal: "g",
		Definition: &Definition{Loop: &Loop{Stop: StopCondition{Kind: StopCommand, Command: "false"}}, Limits: Limits{MaxDuration: Duration(time.Hour)}}})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "first iteration", time.Second, func() bool { return len(runStatus(t, e2, r.ID).Steps) == 1 })
	clk.Advance(time.Hour)
	r = waitStatus(t, e2, r.ID, RunWaiting, 5*time.Second)
	// Used and Max are seconds (what the app's limit card reads).
	if ap := e2.Approvals(); len(ap) != 1 || ap[0].Limit != "duration" || ap[0].Max != 3600 || ap[0].Used < 3600 {
		t.Fatalf("approvals %+v", ap)
	}
	if !strings.Contains(r.Reason, "1h0m0s of 1h0m0s") {
		t.Fatalf("reason %q", r.Reason)
	}
	close(rt2.hold)
	r, _ = e2.Answer(e2.Approvals()[0].ID, AnswerRequest{Decision: "continue"})
	if r.Limits.MaxDuration.D() != 2*time.Hour {
		t.Fatalf("duration limit %s", r.Limits.MaxDuration.D())
	}
	e2.Stop(r.ID)
}

func TestReviewLoopFake(t *testing.T) {
	rt := newFakeRT()
	rounds := 0
	var mu sync.Mutex
	rt.behave = func(s, prompt string) string {
		if strings.Contains(prompt, "· review ") {
			mu.Lock()
			defer mu.Unlock()
			rounds++
			if rounds >= 3 {
				return "Good now.\nVERDICT: APPROVE"
			}
			return fmt.Sprintf("Fix the edge case %d.\nVERDICT: CHANGES", rounds)
		}
		return "implemented"
	}
	e := openTest(t, rt, nil)
	defer e.Close()
	r, err := e.Start(StartRequest{Workflow: KindReview, Dir: t.TempDir(), Goal: "add a parser"})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if r.Iteration != 3 || len(r.Steps) != 6 || r.Reason != "approved" {
		t.Fatalf("run: iteration %d, %d steps, %q", r.Iteration, len(r.Steps), r.Reason)
	}
	author, reviewer := r.Steps[0].Session, r.Steps[1].Session
	if author == reviewer || rt.parentOf(reviewer) != author {
		t.Fatal("the reviewer should be its own node under the author")
	}
	if !strings.Contains(rt.promptsOf(author)[1], "Fix the edge case 1") {
		t.Fatalf("round 2 did not carry the feedback: %q", rt.promptsOf(author)[1])
	}
	if _, err := e.Start(StartRequest{Workflow: KindReview, Dir: t.TempDir(), Goal: "x",
		Definition: &Definition{Review: &Review{Author: Member{Agent: "codex"}, Reviewer: Member{Agent: "codex"}}}}); err == nil {
		t.Fatal("a same-vendor reviewer should be refused")
	}
}

func TestPipelineFake(t *testing.T) {
	rt := newFakeRT()
	rt.behave = func(s, prompt string) string {
		for _, n := range []string{"plan", "build", "check"} {
			if strings.Contains(prompt, "stage") && strings.Contains(prompt, ": "+n+".") {
				return "result of " + n
			}
		}
		return "?"
	}
	e := openTest(t, rt, nil)
	defer e.Close()
	r, err := e.Start(StartRequest{Workflow: KindPipeline, Dir: t.TempDir(), Goal: "feature", Definition: &Definition{Pipeline: &Pipeline{Stages: []Stage{
		{Name: "plan", Member: Member{Agent: "claude"}, Prompt: "plan {{goal}}"},
		{Name: "build", Member: Member{Agent: "codex", Model: "gpt"}, Prompt: "build after: {{previous}}"},
		{Name: "check", Member: Member{Agent: "gemini"}, Prompt: "check after: {{previous}}"},
	}}}})
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if len(r.Steps) != 3 {
		t.Fatalf("%d steps", len(r.Steps))
	}
	for i, s := range r.Steps {
		if i > 0 && rt.parentOf(s.Session) != r.Steps[i-1].Session {
			t.Fatalf("stage %d is not handed off from stage %d", i+1, i)
		}
	}
	if p := rt.promptsOf(r.Steps[2].Session)[0]; !strings.Contains(p, "check after: result of build") {
		t.Fatalf("handoff prompt %q", p)
	}
	// Each stage is told which part of the goal is its own.
	if p := rt.promptsOf(r.Steps[0].Session)[0]; !strings.Contains(p, "The stages, in order: plan → build → check. Do only the plan stage's part of the goal; leave the later stages' parts to them.") {
		t.Fatalf("first stage prompt %q", p)
	}
	if p := rt.promptsOf(r.Steps[2].Session)[0]; !strings.Contains(p, "Do only the check stage's part of the goal.") {
		t.Fatalf("last stage prompt %q", p)
	}
}

func TestPauseResumeAndRestart(t *testing.T) {
	home := t.TempDir()
	rt := newFakeRT()
	rt.hold = make(chan struct{})
	e, err := Open(Options{Home: home, Runtime: rt, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	r, _ := e.Start(StartRequest{Workflow: KindLoop, Dir: work, Goal: "g",
		Definition: &Definition{Loop: &Loop{Stop: StopCondition{Kind: StopCommand, Command: "test -f " + filepath.Join(work, "done")}}, Limits: Limits{MaxIterations: 3}}})
	waitUntil(t, "iteration 1", time.Second, func() bool { return len(runStatus(t, e, r.ID).Steps) == 1 })
	// agentd stops mid-turn: the run comes back paused and resumes.
	e.Close()
	r2, _ := func() (*Run, error) {
		d, _ := openDB(filepath.Join(home, "workflows.db"))
		defer d.Close()
		return d.run(r.ID)
	}()
	if r2.Status != RunPaused || r2.Reason != reasonShutdown {
		t.Fatalf("after close: %s %q", r2.Status, r2.Reason)
	}
	close(rt.hold)
	rt.hold = nil
	e, err = Open(Options{Home: home, Runtime: rt, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	r = waitStatus(t, e, r.ID, RunWaiting, 5*time.Second)
	if r.Iteration != 3 {
		t.Fatalf("iteration %d", r.Iteration)
	}
	// Pause / resume.
	rt.mu.Lock()
	rt.hold = make(chan struct{})
	rt.mu.Unlock()
	r, _ = e.Answer(e.Approvals()[0].ID, AnswerRequest{Decision: "continue", AddIterations: 5})
	waitUntil(t, "iteration 4", time.Second, func() bool { return len(runStatus(t, e, r.ID).Steps) == 4 })
	if _, err := e.Pause(r.ID, false); err != nil {
		t.Fatal(err)
	}
	close(rt.hold)
	r = waitStatus(t, e, r.ID, RunPaused, 5*time.Second)
	if len(r.Steps) != 4 {
		t.Fatalf("paused after %d steps", len(r.Steps))
	}
	os.WriteFile(filepath.Join(r.Dir, "done"), nil, 0o644)
	r, _ = e.Resume(r.ID)
	r = waitStatus(t, e, r.ID, RunDone, 5*time.Second)
	if r.Reason != "stop condition met" {
		t.Fatalf("reason %q", r.Reason)
	}
}

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		gitT(t, dir, args...)
	}
	return dir
}

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestFilesTriggerDebounce(t *testing.T) {
	check := goroutineBaseline(t)
	defer check()
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755)
	tr, err := e.SaveTrigger(Trigger{Kind: TriggerFiles, Dir: dir, Patterns: []string{"src/**/*.go"}, Debounce: Duration(300 * time.Millisecond),
		Goal: "files changed: {{event.summary}}", Overlap: "allow"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // the watcher is up
	// A burst of changes: one run.
	for i := 0; i < 5; i++ {
		os.WriteFile(filepath.Join(dir, "src", fmt.Sprintf("f%d.go", i)), []byte("package x"), 0o644)
		os.WriteFile(filepath.Join(dir, "node_modules", "ignored.go"), []byte("x"), 0o644)
		os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0o644)
		time.Sleep(30 * time.Millisecond)
	}
	waitUntil(t, "files run", 3*time.Second, func() bool {
		runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
		return len(runs) == 1
	})
	time.Sleep(500 * time.Millisecond)
	runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
	if len(runs) != 1 {
		t.Fatalf("%d runs for one burst", len(runs))
	}
	var ev struct {
		Files []string `json:"files"`
	}
	json.Unmarshal(runs[0].Event, &ev)
	if len(ev.Files) != 5 || !strings.HasPrefix(ev.Files[0], "src/f") {
		t.Fatalf("event files %v", ev.Files)
	}
	if !runs[0].Badges.Has(BadgeTrigger) {
		t.Fatalf("badges %q", runs[0].Badges)
	}
	// A new directory is watched too.
	os.MkdirAll(filepath.Join(dir, "src", "deep"), 0o755)
	time.Sleep(100 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "src", "deep", "g.go"), []byte("package y"), 0o644)
	waitUntil(t, "second run", 3*time.Second, func() bool {
		runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
		return len(runs) == 2
	})
	e.Close()
}

func TestGitTriggerAndWebhook(t *testing.T) {
	check := goroutineBaseline(t)
	defer check()
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	repo := initRepo(t)
	tr, err := e.SaveTrigger(Trigger{Kind: TriggerGit, Dir: repo, Branch: "main", Goal: "review new commits:\n{{event.commits}}"})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "baseline", 2*time.Second, func() bool {
		x, _ := e.TriggerByID(tr.ID)
		return len(x.State) > 0
	})
	gitT(t, repo, "commit", "-q", "--allow-empty", "-m", "second commit")
	waitUntil(t, "git run", 3*time.Second, func() bool {
		runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
		return len(runs) == 1
	})
	runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
	if !strings.Contains(runs[0].Vars["event.commits"], "second commit") {
		t.Fatalf("vars %v", runs[0].Vars)
	}
	// Commits made in another worktree of the repository count too.
	wt := filepath.Join(t.TempDir(), "wt")
	gitT(t, repo, "worktree", "add", "-q", "-b", "side", wt)
	gitT(t, wt, "commit", "-q", "--allow-empty", "-m", "on side")
	gitT(t, repo, "merge", "-q", "--ff-only", "side")
	waitUntil(t, "second git run", 3*time.Second, func() bool {
		runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
		return len(runs) == 2
	})

	// Webhook.
	wh, err := e.SaveTrigger(Trigger{Kind: TriggerWebhook, Dir: repo, Goal: "deploy hook: {{event}}", Overlap: "allow"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	e.Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	res, _ := http.Post(srv.URL+"/v1/hooks/"+wh.ID, "application/json", strings.NewReader(`{"x":1}`))
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("no token: %d", res.StatusCode)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/v1/hooks/"+wh.ID, bytes.NewReader([]byte(`{"ref":"refs/heads/main"}`)))
	req.Header.Set("Authorization", "Bearer "+wh.Token)
	req.Header.Set("X-GitHub-Event", "push")
	res, err = http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("webhook: %v %v", err, res.StatusCode)
	}
	var run Run
	json.NewDecoder(res.Body).Decode(&run)
	res.Body.Close()
	if !strings.Contains(string(run.Event), `"x-github-event":"push"`) || run.Trigger != wh.ID {
		t.Fatalf("webhook run %+v", run)
	}
	http.DefaultClient.CloseIdleConnections()
	e.Close()
}

// fakeGH serves canned GitHub answers with ETags.
type fakeGH struct {
	mu   sync.Mutex
	data map[string]string // path prefix -> body
	gets map[string]int
	n304 int
}

func (g *fakeGH) set(prefix, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.data[prefix] = body
}

func (g *fakeGH) Get(ctx context.Context, path, etag string) (GHResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.gets[path]++
	for p, body := range g.data {
		if strings.HasPrefix(path, p) {
			tag := fmt.Sprintf(`"%x"`, len(body)*31+int(body[len(body)/2]))
			if etag == tag {
				g.n304++
				return GHResponse{Status: 304, ETag: tag}, nil
			}
			return GHResponse{Status: 200, Body: []byte(body), ETag: tag}, nil
		}
	}
	return GHResponse{}, fmt.Errorf("404 %s", path)
}

func TestGitHubTrigger(t *testing.T) {
	check := goroutineBaseline(t)
	defer check()
	clk := newFakeClock(time.Now())
	gh := &fakeGH{data: map[string]string{}, gets: map[string]int{}}
	gh.set("repos/o/r/pulls", `[{"id":11,"number":1,"title":"old","html_url":"u1","head":{"ref":"a","sha":"s1"}}]`)
	gh.set("repos/o/r/actions/runs", `{"workflow_runs":[]}`)
	rt := newFakeRT()
	e, err := Open(Options{Home: t.TempDir(), Runtime: rt, Clock: clk, GitHub: gh})
	if err != nil {
		t.Fatal(err)
	}
	tr, err := e.SaveTrigger(Trigger{Kind: TriggerGitHub, Repo: "o/r", Dir: t.TempDir(), Goal: "review {{event.url}}", Overlap: "allow"})
	if err != nil {
		t.Fatal(err)
	}
	if tr.Interval.D() != 5*time.Minute {
		t.Fatalf("interval %s", tr.Interval.D())
	}
	waitUntil(t, "first poll", 2*time.Second, func() bool { return clk.Armed() >= 1 })
	clk.Advance(5 * time.Minute) // unchanged: conditional requests answer 304
	waitUntil(t, "second poll", 2*time.Second, func() bool { gh.mu.Lock(); defer gh.mu.Unlock(); return gh.n304 >= 2 })
	gh.set("repos/o/r/pulls", `[{"id":12,"number":2,"title":"new","html_url":"u2","user":{"login":"bob"},"head":{"ref":"b","sha":"s2"}},{"id":11,"number":1,"title":"old","html_url":"u1","head":{"ref":"a","sha":"s1"}}]`)
	gh.set("repos/o/r/actions/runs", `{"workflow_runs":[{"id":99,"name":"CI","html_url":"u99","head_branch":"main","head_sha":"s9","conclusion":"failure"}]}`)
	waitUntil(t, "armed again", 2*time.Second, func() bool { return clk.Armed() >= 1 })
	clk.Advance(5 * time.Minute)
	waitUntil(t, "two runs", 2*time.Second, func() bool {
		runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
		return len(runs) == 2
	})
	runs, _ := e.Runs(RunFilter{Trigger: tr.ID})
	kinds := runs[0].Vars["event.kind"] + "," + runs[1].Vars["event.kind"]
	if !strings.Contains(kinds, GHPROpened) || !strings.Contains(kinds, GHCIFailed) {
		t.Fatalf("events %s", kinds)
	}
	e.Close()
}

func TestWatchPR(t *testing.T) {
	check := goroutineBaseline(t)
	defer check()
	clk := newFakeClock(time.Now())
	gh := &fakeGH{data: map[string]string{}, gets: map[string]int{}}
	gh.set("repos/o/r/pulls/7/reviews", `[]`)
	gh.set("repos/o/r/pulls/7", `{"state":"open","merged":false,"html_url":"pr7","head":{"sha":"abc1234","ref":"feat"}}`)
	gh.set("repos/o/r/commits/abc1234/check-runs", `{"total_count":2,"check_runs":[{"name":"test","status":"completed","conclusion":"failure","html_url":"c1"},{"name":"lint","status":"completed","conclusion":"success"}]}`)
	rt := newFakeRT()
	e, err := Open(Options{Home: t.TempDir(), Runtime: rt, Clock: clk, GitHub: gh})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	r, err := e.Start(StartRequest{Workflow: KindWatch, Dir: t.TempDir(), Goal: "get PR 7 merged",
		Definition: &Definition{Watch: &Watch{Source: WatchPR, Repo: "o/r", PR: 7, Helper: Member{Agent: "codex"}}}})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "helper for the failed check", 2*time.Second, func() bool {
		r = runStatus(t, e, r.ID)
		return len(r.Steps) == 1 && r.Steps[0].Status == StepDone
	})
	if rt.parentOf(r.Steps[0].Session) != r.Root || !strings.Contains(r.Steps[0].Name, `"test" failed`) {
		t.Fatalf("helper step %+v (root %s)", r.Steps[0], r.Root)
	}
	if !slices.Equal(r.Badges, Badges{BadgeWatch}) {
		t.Fatalf("badges %q", r.Badges)
	}
	// Same failure again: no second helper. Then it merges.
	waitUntil(t, "sleeping", 2*time.Second, func() bool { return clk.Armed() >= 1 })
	clk.Advance(time.Minute)
	waitUntil(t, "sleeping again", 2*time.Second, func() bool { return clk.Armed() >= 1 && len(runStatus(t, e, r.ID).Steps) == 1 })
	gh.set("repos/o/r/pulls/7", `{"state":"closed","merged":true,"html_url":"pr7","head":{"sha":"abc1234","ref":"feat"}}`)
	clk.Advance(time.Minute)
	r = waitStatus(t, e, r.ID, RunDone, 2*time.Second)
	if r.Reason != "merged" || len(r.Steps) != 1 || !rt.isStopped(r.Root) {
		t.Fatalf("run %+v", r)
	}
}

func TestSavedWorkflowsAndAPI(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	mux := http.NewServeMux()
	e.Routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	call := func(method, path string, body any, out any) int {
		var rd *bytes.Reader
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
		req, _ := http.NewRequest(method, srv.URL+path, rd)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if out != nil {
			json.NewDecoder(res.Body).Decode(out)
		}
		return res.StatusCode
	}
	var list []Definition
	call("GET", "/v1/workflows", nil, &list)
	if len(list) != len(Kinds) {
		t.Fatalf("%d built-ins", len(list))
	}
	var d Definition
	if code := call("POST", "/v1/workflows", Definition{Name: "FE+BE+QA", Kind: KindLead, Lead: Member{Agent: "claude"},
		Workers: []Member{{Agent: "agy", Role: "frontend"}, {Agent: "codex", Role: "backend"}, {Agent: "claude", Role: "tests"}}}, &d); code != 200 || d.ID == "" {
		t.Fatalf("save: %d %+v", code, d)
	}
	d.Description = "fixed team"
	call("PUT", "/v1/workflows/"+d.ID, d, &d)
	if code := call("PUT", "/v1/workflows/loop", d, nil); code != 400 {
		t.Fatalf("overwriting a built-in: %d", code)
	}
	var run Run
	if code := call("POST", "/v1/workflows/"+d.ID+"/start", StartRequest{Dir: t.TempDir(), Goal: "build the page"}, &run); code != 200 {
		t.Fatalf("start: %d", code)
	}
	waitStatus(t, e, run.ID, RunDone, 2*time.Second)
	var runs []Run
	call("GET", "/v1/workflows/runs?workflow="+d.ID, nil, &runs)
	if len(runs) != 1 || runs[0].Kind != KindLead || len(runs[0].Def.Workers) != 3 {
		t.Fatalf("runs %+v", runs)
	}
	var sc Schedule
	if code := call("POST", "/v1/schedules", Schedule{Cron: "0 3 * * *", Workflow: d.ID, Dir: t.TempDir(), Goal: "nightly"}, &sc); code != 200 || sc.NextRun == nil {
		t.Fatalf("schedule: %d %+v", code, sc)
	}
	var b Board
	call("GET", "/v1/workflows/board", nil, &b)
	if len(b.Runs) != 1 || len(b.Schedules) != 1 || b.NextRun == nil {
		t.Fatalf("board %+v", b)
	}
	if code := call("POST", "/v1/schedules", Schedule{Cron: "bad"}, nil); code != 400 {
		t.Fatalf("bad cron: %d", code)
	}
	if code := call("DELETE", "/v1/workflows/"+d.ID, nil, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code := call("GET", "/v1/workflows/"+d.ID, nil, nil); code != 404 {
		t.Fatalf("deleted: %d", code)
	}
	// Events stream (replay).
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := 0
	for ev := range e.Events(ctx, 0) {
		if ev.Kind == EvRun {
			got++
		}
		if ev.Seq >= 3 {
			cancel()
		}
	}
	if got == 0 {
		t.Fatal("no run events")
	}
}
