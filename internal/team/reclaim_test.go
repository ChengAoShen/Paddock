package team

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// agentProcs counts the fake agents running: this test binary's children
// started as itself.
func agentProcs(t *testing.T) int {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-o", "ppid=,comm=").Output()
	if err != nil {
		t.Skip("no ps")
	}
	me, n := strconv.Itoa(os.Getpid()), 0
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && f[0] == me && filepath.Base(f[len(f)-1]) == filepath.Base(os.Args[0]) {
			n++
		}
	}
	return n
}

// delegatedTeam is a lead that delegated to one worker; both reported
// done and are idle. It returns the team and the worker.
func delegatedTeam(t *testing.T, e *env, repo string, keep bool) (TeamStatus, store.Session) {
	t.Helper()
	worker := acptest.Script(
		acptest.Step{Write: "w.txt", Content: "work\n"},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "worker finished"})},
	)
	delegate := map[string]any{"task": worker, "agent": "fake", "name": "worker"}
	if keep {
		delegate["keep"] = true
	}
	lead := acptest.Script(
		acptest.Step{Tool: "delegate", Args: args(delegate)},
		acptest.Step{Tool: "wait_for_message", Args: args(map[string]any{"from": "worker", "timeout_seconds": 30})},
		acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "team finished"})},
	)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Reclaim", Description: lead, Dir: repo, Template: TemplateLead,
		Lead: MemberSpec{Agent: "fake"}, AutoApprove: true}, &ts)
	waitFor(t, "lead's done report", 60*time.Second, func() bool {
		x, _ := e.h.db.Session(ts.Lead)
		return x.ReportStatus == "done"
	})
	e.idle(t, ts.Lead, 1)
	ms, _ := e.h.Members(ts.ID)
	var w store.Session
	for _, x := range ms {
		if x.ID != ts.Lead {
			w = x
		}
	}
	if w.ID == "" {
		t.Fatalf("no worker in %+v", ms)
	}
	if keep {
		e.idle(t, w.ID, 1)
	} else {
		waitFor(t, "one-shot worker stopped", 10*time.Second, func() bool {
			m, _ := e.m.Session(w.ID)
			return m.Status == agentd.StatusStopped && m.StopReason == agentd.StopIdle
		})
	}
	waitFor(t, "the worker's messages read", 10*time.Second, func() bool {
		in, _ := e.h.db.Inbox(ts.Lead, true)
		return len(in) == 0
	})
	return ts, w
}

// A worker that reported done keeps its agent process until the idle
// stop ends it after the set time; so does its lead, once nothing it
// delegated is open; a message to the stopped worker resumes it and is
// handed over.
func TestIdleMemberStopsAndResumes(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, true)

	// The problem: after the done report both processes are still up.
	if n := agentProcs(t); n != 2 {
		t.Fatalf("%d agent processes after the done reports, want 2 (lead and worker)", n)
	}
	if got := e.h.ReclaimIdle(ctx, time.Now()); len(got) != 0 {
		t.Fatalf("stopped %v at once", got)
	}
	later := time.Now().Add(DefaultIdleStop + time.Minute)
	if got := e.h.ReclaimIdle(ctx, later); len(got) != 2 || !slices.Contains(got, w.ID) || !slices.Contains(got, ts.Lead) {
		t.Fatalf("stopped %v, want the worker %s and the lead %s", got, w.ID, ts.Lead)
	}
	meta, _ := e.m.Session(w.ID)
	if meta.Status != agentd.StatusStopped || meta.StopReason != agentd.StopIdle {
		t.Fatalf("worker %s %q", meta.Status, meta.StopReason)
	}
	if lm, _ := e.m.Session(ts.Lead); lm.Status != agentd.StatusStopped || lm.StopReason != agentd.StopIdle {
		t.Fatalf("lead %s %q", lm.Status, lm.StopReason)
	}
	waitFor(t, "no agent process", 10*time.Second, func() bool { return agentProcs(t) == 0 })

	// On the wire: stopped, with the reason, in the team and its tree.
	var st TeamStatus
	e.get(t, "/v1/teams/"+ts.ID, &st)
	for _, m := range st.Members {
		if m.ID == w.ID && (m.Live != agentd.StatusStopped || m.StopReason != agentd.StopIdle) {
			t.Errorf("member %s %q", m.Live, m.StopReason)
		}
	}
	var tree []*Node
	e.get(t, "/v1/teams/"+ts.ID+"/tree", &tree)
	if len(tree) != 1 || len(tree[0].Children) != 1 || tree[0].Children[0].StopReason != agentd.StopIdle {
		t.Fatalf("tree %+v", tree)
	}
	var list []agentd.Meta
	e.get(t, "/v1/sessions", &list)
	for _, m := range list {
		if m.ID == w.ID && m.StopReason != agentd.StopIdle {
			t.Errorf("session list: %q", m.StopReason)
		}
	}

	// The lead's message resumes it and reaches it.
	lead, _ := e.h.db.Session(ts.Lead)
	if res, err := e.h.SendFromAgent(lead, w.ID, "one more thing", nil, "message"); err != nil || res.IsError {
		t.Fatal(res, err)
	}
	waitFor(t, "the worker resumed and given the message", 30*time.Second, func() bool {
		in, _ := e.h.db.Inbox(w.ID, true)
		m, _ := e.m.Session(w.ID)
		return len(in) == 0 && m.Status == agentd.StatusIdle && m.Turns >= 1 && m.StopReason == ""
	})
	e.idle(t, w.ID, 2)
	found := false
	for _, ev := range e.h.ReadLog(w.ID) {
		if ev.Kind == agentd.EventPrompt && strings.Contains(string(ev.Data), "one more thing") {
			found = true
		}
	}
	if !found {
		t.Error("the message was not given to the resumed worker")
	}

	// A session the person stopped is not resumed by a message: it waits.
	if err := e.m.Stop(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if e.h.ResumeIdle(w.ID) {
		t.Error("resumed a session the person stopped")
	}
}

// Each exception keeps an idle member's process, at a time well past the
// idle limit; and the lead's own guards.
func TestIdleStopExceptions(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, true)
	later := time.Now().Add(DefaultIdleStop + time.Minute)
	base, _ := e.m.Session(w.ID)
	keep := func(name string, meta agentd.Meta, now time.Time) {
		t.Helper()
		if why := e.h.keepAwake(ctx, w, meta, now, DefaultIdleStop); why == "" {
			t.Errorf("%s: would stop", name)
		}
	}
	if why := e.h.keepAwake(ctx, w, base, later, DefaultIdleStop); why != "" {
		t.Fatalf("the plain idle worker is kept: %s", why)
	}
	for _, st := range []string{agentd.StatusRunning, agentd.StatusWaiting, agentd.StatusStarting, agentd.StatusTerminal} {
		m := base
		m.Status = st
		keep(st, m, later)
		if why := e.h.keepAwake(ctx, w, m, later, 0); why == "" {
			t.Errorf("%s: would sleep under the idle cap", st)
		}
	}
	m := base
	m.Goal = &agentd.SessionGoal{Objective: "x", State: agentd.GoalRunning}
	keep("goal running", m, later)
	m.Goal.State = agentd.GoalPaused
	keep("goal paused", m, later)
	m = base
	m.Allowance = &agentd.AllowanceWait{}
	keep("waiting for allowance", m, later)
	m = base
	m.Queue = []agentd.QueuedPrompt{{ID: "q1", Text: "next"}}
	keep("queued prompt", m, later)
	m = base
	m.QueuePaused = true
	keep("paused queue", m, later)
	m = base
	m.Offline = true
	keep("offline", m, later)
	keep("written to just now", base, time.Now())

	// Unread messages.
	msg, err := e.h.db.Send(store.BusMessage{Team: ts.ID, From: store.ToHuman, To: w.ID, Kind: "message", Text: "hold on"}, []string{w.ID})
	if err != nil {
		t.Fatal(err)
	}
	keep("unread message", base, later)
	_ = e.h.db.MarkRead(w.ID, []int64{msg.ID})

	// Waiting in wait_for_message.
	e.h.mu.Lock()
	e.h.waiters[w.ID] = append(e.h.waiters[w.ID], make(chan struct{}, 1))
	e.h.mu.Unlock()
	keep("waiting for a message", base, later)
	e.h.mu.Lock()
	delete(e.h.waiters, w.ID)
	e.h.mu.Unlock()

	// Open in an app, and opened within the idle time.
	sctx, cancel := context.WithCancel(ctx)
	req, _ := http.NewRequestWithContext(sctx, "GET", e.api.URL+"/v1/sessions/"+w.ID+"/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the viewer counted", 5*time.Second, func() bool { open, _ := e.m.Viewed(w.ID); return open })
	keep("open in the app", base, later)
	cancel()
	res.Body.Close()
	waitFor(t, "the viewer gone", 5*time.Second, func() bool { open, _ := e.m.Viewed(w.ID); return !open })
	keep("opened a minute ago", base, time.Now().Add(time.Minute))
	if why := e.h.keepAwake(ctx, w, base, later, DefaultIdleStop); why != "" {
		t.Errorf("still kept after the viewer left long ago: %s", why)
	}

	// An open terminal.
	if _, err := e.m.StartTerminal(ctx, w.ID, agentd.TermRequest{Kind: agentd.TermShell, Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	keep("open terminal", base, later)
	_ = e.m.KillTerminal(ctx, w.ID, "shell")

	// The lead is kept up while a task it delegated is open (with its doer
	// running), while a sub-agent it opened runs, and while its turn runs;
	// with none of them it may be stopped.
	lead, _ := e.h.db.Session(ts.Lead)
	lbase, _ := e.m.Session(lead.ID)
	why := func() string { return e.h.keepAwake(ctx, lead, lbase, later, DefaultIdleStop) }
	if !e.h.idleStoppable(lead, lbase) {
		t.Fatal("the lead is not idle-stoppable")
	}
	if got := why(); got != "" {
		t.Fatalf("the plain idle lead is kept: %s", got)
	}

	// An open delegation, its doer running.
	d, err := e.h.db.CreateDelegation(store.Delegation{Session: w.ID, By: lead.ID, Team: ts.ID, Task: "more work"})
	if err != nil {
		t.Fatal(err)
	}
	if got := why(); got != "open delegation" {
		t.Errorf("open delegation: %q", got)
	}
	backgroundHeld.Store(true) // the sweep would hand the doer its messages
	got := e.h.ReclaimIdle(ctx, later)
	backgroundHeld.Store(false)
	if slices.Contains(got, lead.ID) {
		t.Errorf("ReclaimIdle stopped the lead with an open delegation: %v", got)
	}
	// its doer was idle long enough and is asleep now: still open
	if m, _ := e.m.Session(w.ID); m.Status != agentd.StatusStopped || m.StopReason != agentd.StopIdle {
		t.Fatalf("doer %s %q, want asleep", m.Status, m.StopReason)
	}
	if got := why(); got != "open delegation" {
		t.Errorf("open delegation, doer asleep: %q", got)
	}
	if _, err := e.m.Resume(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	e.idle(t, w.ID, 0)
	_, _ = e.h.db.UpdateDelegation(d.ID, func(d *store.Delegation) { d.Status = "working" })
	if got := why(); got != "open delegation" {
		t.Errorf("a working report leaves it open: %q", got)
	}
	_, _ = e.h.db.UpdateDelegation(d.ID, func(d *store.Delegation) { d.Status = "done" })
	if got := why(); got != "" {
		t.Errorf("reported done, still kept: %q", got)
	}

	// A live sub-agent.
	sub := store.Session{ID: lead.ID + ":tc1", Parent: lead.ID, Kind: store.KindSubagent, Status: "running", ToolCall: "tc1", Agent: "fake"}
	if err := putRow(e.h.db, sub); err != nil {
		t.Fatal(err)
	}
	if got := why(); got != "sub-agent" {
		t.Errorf("live sub-agent: %q", got)
	}
	_, _ = e.h.db.UpdateSession(sub.ID, func(x *store.Session) { x.Status = "done" })
	if got := why(); got != "" {
		t.Errorf("finished sub-agent, still kept: %q", got)
	}

	// A running turn.
	running := lbase
	running.Status = agentd.StatusRunning
	if got := e.h.keepAwake(ctx, lead, running, later, DefaultIdleStop); got == "" {
		t.Error("a running turn would be stopped")
	}

	// An open delegation whose doer the person stopped keeps nothing up:
	// the doer reports nothing until it runs again, and that report wakes
	// the lead.
	if _, err := e.h.db.CreateDelegation(store.Delegation{Session: w.ID, By: lead.ID, Team: ts.ID, Task: "even more"}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Stop(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if got := why(); got != "" {
		t.Errorf("open delegation to a stopped doer keeps the lead: %q", got)
	}

	// Who the member-only actions (the cap, Sleep idle, dismiss) never
	// stop: the lead, a fork, the advisor; and no one when the setting is 0.
	lm, _ := e.m.Session(ts.Lead)
	if e.h.reclaimable(lead, lm) {
		t.Error("the lead is reclaimable")
	}
	fork := w
	fork.Origin = "fork"
	if e.h.reclaimable(fork, base) {
		t.Error("a fork is reclaimable")
	}
	adv := base
	adv.Role = agentd.RoleAdvisor
	if e.h.reclaimable(w, adv) {
		t.Error("an advisor is reclaimable")
	}
	zero := 0
	if _, err := e.h.SetReclaimSettings(ReclaimSettings{IdleMinutes: &zero}); err != nil {
		t.Fatal(err)
	}
	if got := e.h.ReclaimIdle(ctx, later.Add(24*time.Hour)); len(got) != 0 {
		t.Errorf("setting 0 stopped %v", got)
	}
	var s ReclaimSettings
	e.get(t, "/v1/reclaim", &s)
	if s.IdleMinutes == nil || *s.IdleMinutes != 0 {
		t.Errorf("settings %+v", s)
	}
}

func gitIn(t *testing.T, dir string, a ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, a...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", a, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (e *env) clean(t *testing.T, team string, req CleanRequest) MemberWorktree {
	t.Helper()
	var res CleanResult
	e.post(t, "/v1/teams/"+team+"/worktrees/clean", req, &res)
	if len(res.Worktrees) != 1 {
		t.Fatalf("worktrees %+v", res.Worktrees)
	}
	return res.Worktrees[0]
}

// The clean action on a real repository: a worker's worktree with an
// uncommitted file, then with a commit not merged, is listed with why and
// left; once the lead merged it, it is safe and goes (with its branch). A
// worktree with unmerged commits goes only when named, and its branch
// stays. Purging a conversation keeps a worktree that is not safe.
// The safety check: a member whose recorded worktree is not one Paddock
// made in its repository is listed with the error and never removed.
func TestCleanWorktrees(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	ts, w := delegatedTeam(t, e, repo, true)
	lead, _ := e.m.Session(ts.Lead)

	meta, _ := e.m.Session(w.ID)
	x, _ := e.h.db.Session(w.ID)
	for _, p := range []string{repo, t.TempDir(), filepath.Dir(meta.Worktree)} {
		m := meta
		m.Worktree = p
		got := e.h.InspectWorktree(ctx, x, m)
		if got.Blocked != "error" || got.Safe || got.Error == "" {
			t.Errorf("%s: %+v", p, got)
		}
		if err := e.h.removeWorktree(ctx, x, m, got); err == nil {
			t.Errorf("%s: removed", p)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".git")); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.m.Session(w.ID); m.Status != agentd.StatusIdle {
		t.Errorf("a refused removal stopped the worker: %s", m.Status)
	}

	dry := e.clean(t, ts.ID, CleanRequest{DryRun: true})
	if dry.Session != w.ID || dry.Changes != 1 || dry.Unmerged != 0 || dry.Safe || dry.Blocked != "" || dry.Path != w.Worktree {
		t.Fatalf("dirty: %+v", dry)
	}
	if got := e.clean(t, ts.ID, CleanRequest{}); got.Removed {
		t.Fatal("removed a dirty worktree nobody named")
	}
	gitIn(t, w.Worktree, "add", "w.txt")
	gitIn(t, w.Worktree, "commit", "-q", "-m", "work")
	if got := e.clean(t, ts.ID, CleanRequest{DryRun: true}); got.Changes != 0 || got.Unmerged != 1 || got.Safe {
		t.Fatalf("unmerged: %+v", got)
	}
	if got := e.clean(t, ts.ID, CleanRequest{}); got.Removed {
		t.Fatal("removed an unmerged worktree nobody named")
	}
	gitIn(t, lead.Worktree, "merge", "-q", "--no-edit", w.Branch)
	got := e.clean(t, ts.ID, CleanRequest{DryRun: true})
	if !got.Safe || got.Removed {
		t.Fatalf("merged: %+v", got)
	}
	if _, err := os.Stat(w.Worktree); err != nil {
		t.Fatal("a dry run removed it")
	}
	if got = e.clean(t, ts.ID, CleanRequest{}); !got.Removed || got.Error != "" {
		t.Fatalf("clean: %+v", got)
	}
	if _, err := os.Stat(w.Worktree); !os.IsNotExist(err) {
		t.Error("the worktree is still there")
	}
	if b := gitIn(t, repo, "branch", "--list", w.Branch); b != "" {
		t.Errorf("merged branch kept: %q", b)
	}
	if m, _ := e.m.Session(w.ID); m.Status != agentd.StatusStopped {
		t.Errorf("worker %s after its worktree went", m.Status)
	}
	var res CleanResult
	e.post(t, "/v1/teams/"+ts.ID+"/worktrees/clean", CleanRequest{DryRun: true}, &res)
	if len(res.Worktrees) != 0 {
		t.Errorf("listed after removal: %+v", res.Worktrees)
	}

	// Deleting the team for good: the lead's worktree has the merge, not on
	// main: kept, and said so.
	out, err := e.h.Delete(ctx, ts.Lead, true)
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := out["kept_worktrees"].([]MemberWorktree)
	if len(kept) != 1 || kept[0].Session != ts.Lead || kept[0].Unmerged == 0 {
		t.Fatalf("kept %+v", out)
	}
	if _, err := os.Stat(lead.Worktree); err != nil {
		t.Error("the lead's unmerged worktree was removed")
	}

	// A second team: an unmerged worktree removed because it was named;
	// its branch, with the commit, stays.
	ts2, w2 := delegatedTeam(t, e, repo, true)
	gitIn(t, w2.Worktree, "add", "w.txt")
	gitIn(t, w2.Worktree, "commit", "-q", "-m", "work 2")
	if got := e.clean(t, ts2.ID, CleanRequest{Remove: []string{w2.ID}}); !got.Removed || got.Unmerged != 1 {
		t.Fatalf("named: %+v", got)
	}
	if b := gitIn(t, repo, "branch", "--list", w2.Branch); b == "" {
		t.Error("the unmerged branch was deleted with its worktree")
	}

	// A purged conversation's clean, merged worktree goes.
	_, w3 := delegatedTeam(t, e, repo, true)
	gitIn(t, w3.Worktree, "clean", "-fdq")
	if _, err := e.h.Delete(ctx, w3.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w3.Worktree); !os.IsNotExist(err) {
		t.Error("a clean merged worktree kept on purge")
	}
}

func TestOneShotMemberClosesAndAcceptsAnotherTask(t *testing.T) {
	e := newEnv(t)
	ts, w := delegatedTeam(t, e, gitRepo(t), false)
	if _, err := os.Stat(filepath.Join(w.Worktree, "w.txt")); err != nil {
		t.Fatal(err)
	}
	if w.Branch == "" || len(e.h.ReadLog(w.ID)) == 0 {
		t.Fatal("missing branch or conversation history")
	}
	waitFor(t, "one agent process", 10*time.Second, func() bool { return agentProcs(t) == 1 })
	lead, _ := e.h.db.Session(ts.Lead)
	if res, err := e.h.SendFromAgent(lead, "*", "a broadcast after completion", nil, "message"); err != nil || res.IsError {
		t.Fatal(res.Joined(), err)
	}
	waitFor(t, "one-shot member handled the broadcast and closed again", 15*time.Second, func() bool {
		m, _ := e.m.Session(w.ID)
		if m.Status != agentd.StatusStopped {
			return false
		}
		for _, event := range e.h.ReadLog(w.ID) {
			if event.Kind == agentd.EventPrompt && strings.Contains(string(event.Data), "a broadcast after completion") {
				return true
			}
		}
		return false
	})
	task := acptest.Script(acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "second task"})})
	res := e.call(t, ts.Lead, "delegate", map[string]any{"to": w.ID, "task": task})
	if res.IsError {
		t.Fatal(res.Joined())
	}
	waitFor(t, "second report and closure", 15*time.Second, func() bool {
		x, _ := e.h.db.Session(w.ID)
		m, _ := e.m.Session(w.ID)
		return x.ReportSummary == "second task" && m.Status == agentd.StatusStopped
	})
	if err := os.Rename(w.Worktree, filepath.Join(filepath.Dir(w.Worktree), "missing-member")); err != nil {
		t.Fatal(err)
	}
	// Its worktree gone: the resume makes it again on its branch.
	res = e.call(t, ts.Lead, "delegate", map[string]any{"to": w.ID, "task": task})
	if res.IsError {
		t.Fatalf("resume with its worktree gone: %s", res.Joined())
	}
	if b := worktree.CurrentBranch(w.Worktree); b != w.Branch {
		t.Fatalf("worktree made again on %q, want %q", b, w.Branch)
	}
}

func TestDismissScopeAndForce(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	ts, caller := delegatedTeam(t, e, repo, true)
	_, outsider := delegatedTeam(t, e, repo, true)
	start := func(parent, name, task string) string {
		t.Helper()
		res := e.call(t, parent, "delegate", map[string]any{"task": task, "name": name, "keep": true})
		var out struct{ Session string }
		if res.IsError || json.Unmarshal([]byte(res.Joined()), &out) != nil || out.Session == "" {
			t.Fatal(res.Joined())
		}
		return out.Session
	}
	child := start(caller.ID, "child", "hello")
	sibling := start(ts.Lead, "sibling", "hello")
	running := start(caller.ID, "busy", acptest.Script(acptest.Step{Tool: "wait_for_message", Args: args(map[string]any{"timeout_seconds": 30})}))
	e.idle(t, child, 1)
	e.idle(t, sibling, 1)
	c, _ := e.h.db.Session(child)
	gitIn(t, c.Worktree, "commit", "-q", "--allow-empty", "-m", "unmerged child work")
	waitFor(t, "busy member running", 10*time.Second, func() bool {
		m, _ := e.m.Session(running)
		return m.Status == agentd.StatusRunning
	})
	dismiss := func(to string, force bool) mcpbus.Result {
		return e.call(t, caller.ID, "dismiss", map[string]any{"to": to, "force": force})
	}
	if res := dismiss(running, false); !res.IsError {
		t.Fatal("dismissed a running member without force")
	}
	if res := dismiss(sibling, false); !res.IsError {
		t.Fatal("dismissed a sibling")
	}
	res := dismiss("idle", false)
	var out dismissResult
	if res.IsError || json.Unmarshal([]byte(res.Joined()), &out) != nil || !slices.Equal(out.Closed, []string{child}) {
		t.Fatal(res.Joined())
	}
	if len(out.Unmerged) != 1 || out.Unmerged[0].Branch != c.Branch || out.Unmerged[0].Unmerged != 1 {
		t.Fatalf("unexpected unmerged branches: %+v", out.Unmerged)
	}
	for _, id := range []string{sibling, outsider.ID, running} {
		if m, _ := e.m.Session(id); m.Status == agentd.StatusStopped {
			t.Fatalf("dismiss idle closed %s", id)
		}
	}
	if res := dismiss(running, true); res.IsError {
		t.Fatal(res.Joined())
	}
	if m, _ := e.m.Session(running); m.Status != agentd.StatusStopped || m.StopReason != agentd.StopIdle {
		t.Fatalf("forced dismissal status: %s (%s)", m.Status, m.StopReason)
	}
}

func TestReclaimIdleCap(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	ts1, oldest := delegatedTeam(t, e, gitRepo(t), true)
	ts2, newer := delegatedTeam(t, e, gitRepo(t), true)
	ts3, kept := delegatedTeam(t, e, gitRepo(t), true)
	ts4, unread := delegatedTeam(t, e, gitRepo(t), true)

	// From here the test's own ReclaimIdle calls are the only ones that
	// act: the Hub's sweep would hand "hold on" to the unread member (it
	// would then be one more idle member over the cap, stopped too), and
	// the minute's ReclaimIdle runs at the real time, not the test's.
	backgroundHeld.Store(true)
	t.Cleanup(func() { backgroundHeld.Store(false) })
	e.h.setSleep(kept.ID, ReclaimKeep)
	if _, err := e.h.db.Send(store.BusMessage{Team: unread.Team, From: store.ToHuman,
		To: unread.ID, Kind: "message", Text: "hold on"}, []string{unread.ID}); err != nil {
		t.Fatal(err)
	}

	var defaults ReclaimSettings
	e.get(t, "/v1/reclaim", &defaults)
	if defaults.MaxIdleAlive == nil || *defaults.MaxIdleAlive != 4 {
		t.Fatalf("expected max_idle_alive default of 4, got %+v", defaults)
	}
	for _, value := range []int{-1, 101} {
		if _, err := e.h.SetReclaimSettings(ReclaimSettings{MaxIdleAlive: &value}); err == nil {
			t.Fatalf("accepted invalid cap %d", value)
		}
	}
	setCap := func(n int) {
		t.Helper()
		if _, err := e.h.SetReclaimSettings(ReclaimSettings{MaxIdleAlive: &n}); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().Add(2 * capGrace) // past the grace for what has just worked
	setCap(0)
	if got := e.h.ReclaimIdle(ctx, now); len(got) != 0 {
		t.Fatalf("disabled cap stopped %v", got)
	}

	setCap(1)
	// one a person has open, and ones active a moment ago, are left be
	sctx, cancel := context.WithCancel(ctx)
	req, _ := http.NewRequestWithContext(sctx, "GET", e.api.URL+"/v1/sessions/"+oldest.ID+"/events", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the viewer counted", 5*time.Second, func() bool { open, _ := e.m.Viewed(oldest.ID); return open })
	if got := e.h.ReclaimIdle(ctx, now); slices.Contains(got, oldest.ID) {
		t.Fatalf("the cap stopped the member a person has open: %v", got)
	}
	cancel()
	res.Body.Close()
	waitFor(t, "the viewer gone", 5*time.Second, func() bool { open, _ := e.m.Viewed(oldest.ID); return !open })
	if got := e.h.ReclaimIdle(ctx, time.Now()); len(got) != 0 {
		t.Fatalf("the cap stopped members active a moment ago: %v", got)
	}
	if got := e.h.ReclaimIdle(ctx, now); !slices.Equal(got, []string{oldest.ID}) {
		t.Fatalf("cap stopped %v, want only the oldest worker %s", got, oldest.ID)
	}
	if meta, _ := e.m.Session(oldest.ID); meta.Status != agentd.StatusStopped || meta.StopReason != agentd.StopIdle {
		t.Fatalf("oldest worker status=%s reason=%q", meta.Status, meta.StopReason)
	}
	for _, id := range []string{newer.ID, kept.ID, unread.ID, ts1.Lead} {
		if meta, _ := e.m.Session(id); meta.Status != agentd.StatusIdle {
			t.Errorf("session %s should still be idle, got %s", id, meta.Status)
		}
	}

	// "Stop idle agents" puts a team's idle members to sleep at once,
	// without waiting for the idle time (a kept one too); never the lead,
	// nor one with unread messages. A dry run only counts them; across
	// teams, it takes every team's.
	if got, err := e.h.SleepIdleNow(ctx, ts2.ID, true); err != nil || !slices.Equal(got, []string{newer.ID}) {
		t.Fatalf("dry run %v %v, want the worker", got, err)
	}
	dry, err := e.h.SleepAllIdleNow(ctx, true)
	if err != nil || len(dry) != 2 || !slices.Contains(dry, newer.ID) || !slices.Contains(dry, kept.ID) {
		t.Fatalf("sleep-all dry run %v %v, want %s and %s", dry, err, newer.ID, kept.ID)
	}
	if meta, _ := e.m.Session(newer.ID); meta.Status != agentd.StatusIdle {
		t.Fatalf("a dry run stopped it: %s", meta.Status)
	}
	if got, err := e.h.SleepIdleNow(ctx, ts2.ID, false); err != nil || !slices.Equal(got, []string{newer.ID}) {
		t.Fatalf("stopped %v %v", got, err)
	}
	if got, err := e.h.SleepAllIdleNow(ctx, false); err != nil || !slices.Equal(got, []string{kept.ID}) {
		t.Fatalf("sleep-all %v %v, want %s", got, err, kept.ID)
	}
	for _, id := range []string{newer.ID, kept.ID} {
		if m, _ := e.m.Session(id); m.Status != agentd.StatusStopped || m.StopReason != agentd.StopIdle {
			t.Fatalf("worker %s: status=%s reason=%q", id, m.Status, m.StopReason)
		}
	}
	if m, _ := e.m.Session(unread.ID); m.Status != agentd.StatusIdle {
		t.Errorf("the member with unread messages put to sleep: %s", m.Status)
	}
	for _, lead := range []string{ts1.Lead, ts2.Lead, ts3.Lead, ts4.Lead} {
		if m, _ := e.m.Session(lead); m.Status != agentd.StatusIdle {
			t.Errorf("lead %s put to sleep: %s", lead, m.Status)
		}
	}
	if _, err := e.h.SleepIdleNow(ctx, "t_nope", true); err == nil {
		t.Fatal("no error for a team that is not there")
	}
}
