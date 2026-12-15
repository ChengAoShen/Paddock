package sample

import (
	"context"
	"testing"
	"time"

	"paddock/app/client"
)

// The sample: the lead runs two tasks (one stops, the other has ended),
// the flaky test's Codex has a goal, its controls and /review act on it.
func TestMockBackground(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	d, _ := m.Session(ctx, "a-lead")
	if len(d.Tasks) != 2 || !d.Tasks[0].Running() || d.Tasks[1].Running() {
		t.Fatalf("lead's tasks = %+v", d.Tasks)
	}
	if err := m.StopBackground(ctx, "a-lead", "bg-dev"); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Session(ctx, "a-lead")
	if d.Tasks[0].Status != client.TaskStopped || d.Items[len(d.Items)-1].Text != "Background task stopped: Start the web dev server" {
		t.Errorf("stopped: %+v, %+v", d.Tasks[0], d.Items[len(d.Items)-1])
	}
	b, _ := m.Session(ctx, "a-flaky")
	if b.Goal == nil || b.Goal.Status != client.GoalPaused || b.Goal.By != client.GoalByProgram || !client.HasCommand(b.Commands, client.CmdGoal) || !client.HasCommand(b.Commands, client.CmdReviewBranch) {
		t.Fatalf("a-flaky: goal %+v, commands %+v", b.Goal, b.Commands)
	}
	for _, step := range []struct{ action, want string }{{client.GoalResume, client.GoalRunning}, {client.GoalPause, client.GoalPaused}, {client.GoalStop, client.GoalStopped}, {"clear", ""}} {
		if err := m.ControlGoal(ctx, "a-flaky", step.action, ""); err != nil {
			t.Fatal(err)
		}
		b, _ = m.Session(ctx, "a-flaky")
		if (b.Goal == nil) != (step.want == "") || (b.Goal != nil && b.Goal.Status != step.want) {
			t.Errorf("after %s: %+v", step.action, b.Goal)
		}
	}
	m.delay = time.Millisecond
	_ = m.Prompt(ctx, "a-flaky", client.PromptInput{Text: "/review-branch main"})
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
