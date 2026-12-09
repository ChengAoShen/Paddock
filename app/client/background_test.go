package client

import (
	"context"
	"testing"
	"time"
)

// A background task folds from its updates: announced, its output as it
// comes, its end; the end is a quiet line ("Background task finished:
// …"), and an agent that restarts takes its tasks with it, silently.
func TestFoldBackgroundTasks(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "async_task_progress", "asyncTaskId": "t9", "output": "never announced"})
	f.update(map[string]any{"sessionUpdate": "async_task_spawned", "asyncTaskId": "t1", "name": "Start the dev server", "taskType": "shell",
		"canStop": true, "toolCallId": "tc1", "command": "npm run dev"})
	f.update(map[string]any{"sessionUpdate": "async_task_spawned", "asyncTaskId": "t2", "description": "Run the tests", "taskType": "shell"})
	f.update(map[string]any{"sessionUpdate": "async_task_progress", "asyncTaskId": "t1", "output": "ready on :5173"})
	if n := len(f.c.tasks); n != 2 {
		t.Fatalf("tasks = %+v", f.c.tasks)
	}
	t1 := f.c.tasks[0]
	if t1.ID != "t1" || t1.Title != "Start the dev server" || t1.Command != "npm run dev" || t1.Type != "shell" || !t1.CanStop ||
		t1.Status != TaskRunning || t1.Output != "ready on :5173" || t1.Started.IsZero() || !t1.Ended.IsZero() {
		t.Errorf("t1 = %+v", t1)
	}
	if t2 := f.c.tasks[1]; t2.Title != "Run the tests" || t2.CanStop {
		t.Errorf("t2 = %+v", t2)
	}
	if len(f.c.items) != 0 {
		t.Errorf("a task's start made lines: %+v", f.c.items)
	}
	f.update(map[string]any{"sessionUpdate": "async_task_state_update", "asyncTaskId": "t2", "state": "completed", "summary": "exit code 0", "output": "ok"})
	f.update(map[string]any{"sessionUpdate": "async_task_state_update", "asyncTaskId": "t2", "state": "completed"}) // told again: one line
	wantNotes(t, f.c, "task: Background task finished: Run the tests")
	if n := f.c.items[0].Note; n.Title != "Run the tests" || n.Detail != TaskDone || n.Severity != "info" {
		t.Errorf("note = %+v", n)
	}
	if t2 := f.c.tasks[1]; t2.Status != TaskDone || t2.Ended.IsZero() || t2.Summary != "exit code 0" || t2.Output != "ok" {
		t.Errorf("t2 ended = %+v", t2)
	}
	f.update(map[string]any{"sessionUpdate": "async_task_state_update", "asyncTaskId": "t3", "name": "Build", "state": "failed"})
	if len(f.c.items) != 2 || f.c.items[1].Text != "Background task failed: Build" || f.c.items[1].Note.Severity != "warning" {
		t.Errorf("a failed task's line: %+v", f.c.items[len(f.c.items)-1])
	}
	f.event("ready", map[string]any{})
	if t1 := f.c.tasks[0]; t1.Status != TaskStopped || t1.Ended.IsZero() {
		t.Errorf("after the agent restarted: %+v", t1)
	}
	if len(f.c.items) != 2 {
		t.Errorf("the restart made lines: %+v", f.c.items)
	}
}

// The goal is what agentd's last "goal" event says, whoever runs it; null
// takes it away. The program's own goal_update is agentd's to fold, and
// a prompt the goal sent is marked.
func TestFoldGoal(t *testing.T) {
	f := newFolder()
	started := time.Date(2026, 12, 9, 4, 5, 58, 0, time.UTC)
	f.event("goal", map[string]any{"objective": "Ship it", "by": "paddock", "state": "running", "round": 2, "max_rounds": 10, "started": started})
	if g := f.c.goal; g == nil || *g != (Goal{Objective: "Ship it", By: GoalByPaddock, Status: GoalRunning, Round: 2, MaxRounds: 10, Started: started}) || !g.Active() {
		t.Fatalf("goal = %+v", g)
	}
	f.update(map[string]any{"sessionUpdate": "goal_update", "goal": map[string]any{"objective": "Other", "status": "complete"}})
	if f.c.goal.Objective != "Ship it" {
		t.Errorf("a goal_update folded: %+v", f.c.goal)
	}
	f.event("goal", map[string]any{"objective": "Ship it", "by": "program", "state": "failed", "reason": "blocked", "note": "no key"})
	if g := f.c.goal; g.Status != GoalFailed || g.Reason != GoalReasonBlocked || g.Note != "no key" || g.Active() {
		t.Errorf("failed = %+v", g)
	}
	// The program's goal ended without the agent saying it was met: paused,
	// for the person to resume or stop.
	f.event("goal", map[string]any{"objective": "Ship it", "by": "program", "state": "paused", "reason": "unconfirmed"})
	if g := f.c.goal; g.Status != GoalPaused || g.Reason != GoalReasonUnconfirmed || !g.Active() {
		t.Errorf("unconfirmed = %+v", g)
	}
	f.event("goal", map[string]any{"objective": "Ship it", "by": "program", "state": "done", "ended": started})
	if g := f.c.goal; g.Status != GoalDone || g.Reason != "" || g.Active() {
		t.Errorf("done = %+v", g)
	}
	f.event("goal", nil)
	if f.c.goal != nil {
		t.Errorf("taken away = %+v", f.c.goal)
	}
	f.event("prompt", map[string]any{"text": "/goal Ship it", "origin": "goal"})
	if it := f.c.items[len(f.c.items)-1]; it.Kind != "user" || !it.Goal {
		t.Errorf("the goal's prompt = %+v", it)
	}
	// A round of Paddock's: the goal's line says its mark.
	f.event("prompt", map[string]any{"text": "[Paddock goal] Round 2: carry on", "origin": "goal"})
	if it := f.c.items[len(f.c.items)-1]; !it.Goal || it.Text != "Round 2: carry on" {
		t.Errorf("a round's prompt = %+v", it)
	}
}

// A review is one card: running when it starts, with its findings when it
// ends.
func TestFoldReview(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "review_update", "id": "rv1", "status": "started", "target": "current changes"})
	if len(f.c.items) != 1 || f.c.items[0].Kind != "review" || !f.c.items[0].Review.Running || f.c.items[0].Review.Target != "current changes" {
		t.Fatalf("started = %+v", f.c.items)
	}
	f.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "looking"}})
	f.update(map[string]any{"sessionUpdate": "review_update", "id": "rv1", "status": "completed", "target": "current changes", "text": "One issue.",
		"findings": []any{map[string]any{"title": "Guard the divisor", "body": "b may be 0", "file": "/w/main.go", "start": 5, "end": 7, "priority": "P1"}}})
	if len(f.c.items) != 2 {
		t.Fatalf("items = %+v", f.c.items)
	}
	r := f.c.items[0].Review
	want := ReviewFinding{Title: "Guard the divisor", Body: "b may be 0", File: "/w/main.go", Start: 5, End: 7, Priority: "P1"}
	if r.Running || r.Text != "One issue." || len(r.Findings) != 1 || r.Findings[0] != want {
		t.Errorf("completed = %+v", r)
	}
	if f.c.items[0].Text != "Review of current changes: One issue.\n- Guard the divisor (/w/main.go)" {
		t.Errorf("text = %q", f.c.items[0].Text)
	}
}

// The sample: the lead runs two tasks (one stops, the other has ended),
// the flaky test's Codex has a goal, its controls and /review act on it.
func TestMockBackground(t *testing.T) {
	m := NewMock(false)
	ctx := context.Background()
	d, _ := m.Session(ctx, "a-lead")
	if len(d.Tasks) != 2 || !d.Tasks[0].Running() || d.Tasks[1].Running() {
		t.Fatalf("lead's tasks = %+v", d.Tasks)
	}
	if err := m.StopBackground(ctx, "a-lead", "bg-dev"); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, "a-lead")
	if d.Tasks[0].Status != TaskStopped || d.Items[len(d.Items)-1].Text != "Background task stopped: Start the web dev server" {
		t.Errorf("stopped: %+v, %+v", d.Tasks[0], d.Items[len(d.Items)-1])
	}
	b, _ := m.Session(ctx, "a-flaky")
	if b.Goal == nil || b.Goal.Status != GoalPaused || b.Goal.By != GoalByProgram || !HasCommand(b.Commands, CmdGoal) || !HasCommand(b.Commands, CmdReviewBranch) {
		t.Fatalf("a-flaky: goal %+v, commands %+v", b.Goal, b.Commands)
	}
	for _, step := range []struct{ action, want string }{{GoalResume, GoalRunning}, {GoalPause, GoalPaused}, {GoalStop, GoalStopped}, {"clear", ""}} {
		if err := m.ControlGoal(ctx, "a-flaky", step.action, ""); err != nil {
			t.Fatal(err)
		}
		b, _ = m.Session(ctx, "a-flaky")
		if (b.Goal == nil) != (step.want == "") || (b.Goal != nil && b.Goal.Status != step.want) {
			t.Errorf("after %s: %+v", step.action, b.Goal)
		}
	}
	m.delay = time.Millisecond
	_ = m.Prompt(ctx, "a-flaky", PromptInput{Text: "/review-branch main"})
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, _ := m.Session(ctx, "a-flaky")
		if it := f.Items[len(f.Items)-1]; it.Kind == "review" {
			if it.Review.Target != "changes against main" || len(it.Review.Findings) != 2 {
				t.Errorf("review = %+v", it.Review)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no review card")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
