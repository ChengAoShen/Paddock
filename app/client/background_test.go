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

// The goal is what the last goal_update says; null clears it.
func TestFoldGoal(t *testing.T) {
	f := newFolder()
	f.update(map[string]any{"sessionUpdate": "goal_update", "goal": map[string]any{"objective": "Ship it", "status": "active", "tokensUsed": 1621, "timeUsedSeconds": 4}})
	if g := f.c.goal; g == nil || *g != (Goal{Objective: "Ship it", Status: "active", TokensUsed: 1621, Seconds: 4}) {
		t.Fatalf("goal = %+v", g)
	}
	f.update(map[string]any{"sessionUpdate": "goal_update", "goal": map[string]any{"objective": "Ship it", "status": "paused"}})
	if f.c.goal.Status != "paused" {
		t.Errorf("paused = %+v", f.c.goal)
	}
	f.update(map[string]any{"sessionUpdate": "goal_update", "goal": nil})
	if f.c.goal != nil {
		t.Errorf("cleared = %+v", f.c.goal)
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
	if b.Goal == nil || b.Goal.Status != "paused" || !HasCommand(b.Commands, CmdGoal) || !HasCommand(b.Commands, CmdReviewBranch) {
		t.Fatalf("a-flaky: goal %+v, commands %+v", b.Goal, b.Commands)
	}
	for _, step := range []struct{ action, want string }{{"resume", "active"}, {"pause", "paused"}, {"clear", ""}} {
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
