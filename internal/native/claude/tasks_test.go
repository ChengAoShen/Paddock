package claude

import (
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
)

// taskUpdates are the async task updates so far, as kind:id:fields.
func (c *client) taskUpdates() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, u := range c.updates {
		if t := u.Task; t != nil {
			stop := ""
			if t.CanStop != nil {
				stop = "stop"
			}
			out = append(out, strings.Join([]string{u.Kind, t.ID, t.Name, t.TaskType, t.ToolCallID, t.Command, t.State, t.Summary, t.Output, stop}, "|"))
		}
	}
	return out
}

// waitTasks waits for an async task update that has want in it.
func (c *client) waitTasks(want string) []string {
	c.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := c.taskUpdates()
		for _, u := range got {
			if strings.Contains(u, want) {
				return got
			}
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("no task update with %q in:\n  %s", want, strings.Join(got, "\n  "))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A command Claude Code runs in the background is a task: announced once
// it is (its tool call and command following when the level told of it
// first; a housekeeping task never), its output's last lines read with
// get_task_output, stopped with stop_task, its end told with the summary.
func TestBackgroundTask(t *testing.T) {
	old := taskPoll
	taskPoll = 30 * time.Millisecond
	defer func() { taskPoll = old }()
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("bg")); err != nil || stop != acp.StopEndTurn {
		t.Fatalf("prompt = %q, %v", stop, err)
	}
	if !strings.Contains(c.text(), "started stop=true") {
		t.Errorf("initialize did not declare perTaskStopAffordance: %q", c.text())
	}
	got := c.waitTasks("tick 2")
	want := []string{
		"async_task_spawned|t1|Start the dev server|shell||||||stop",
		"async_task_progress|t1|||tu1|npm run dev||||",
		"async_task_progress|t1|||||||tick 1\ntick 2|",
	}
	if strings.Join(got[:3], "\n") != strings.Join(want, "\n") {
		t.Fatalf("task updates:\n  %q\nwant:\n  %q", got, want)
	}
	for _, u := range got {
		if strings.Contains(u, "|t0|") {
			t.Errorf("a housekeeping task was told: %q", u)
		}
	}

	var res acp.AsyncTaskStopResponse
	c.call(acp.AsyncTaskStopMethod, acp.AsyncTaskStopRequest{SessionID: s.SessionID, AsyncTaskID: "t1"}, &res)
	if !res.Stopped {
		t.Fatalf("stop = %+v", res)
	}
	got = c.waitTasks("async_task_state_update")
	end := got[len(got)-1]
	// The task's end (its output read once more is what was told, so not
	// told again); the fake says the stop_task request it got, exactly, as
	// the end's error.
	if want := `async_task_state_update|t1|||||stopped|{"subtype":"stop_task","task_id":"t1"}||`; end != want {
		t.Fatalf("end = %q, want %q", end, want)
	}
	time.Sleep(100 * time.Millisecond)
	got = c.taskUpdates()
	n := 0
	for _, u := range got {
		if strings.HasPrefix(u, "async_task_state_update") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the end told %d times: %q", n, got)
	}
	// A task that ended stops no more.
	c.call(acp.AsyncTaskStopMethod, acp.AsyncTaskStopRequest{SessionID: s.SessionID, AsyncTaskID: "t1"}, &res)
	if res.Stopped {
		t.Error("an ended task was stopped again")
	}
}

func TestBackgroundAgentCompletionMatchesTool(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	if _, err := c.prompt(s.SessionID, acp.TextBlock("bgagent")); err != nil {
		t.Fatal(err)
	}
	got := c.taskUpdates()
	if len(got) != 2 || !strings.Contains(got[0], "|agent|agent-tool|") || !strings.Contains(got[1], "|completed|Explored|") {
		t.Fatalf("background agent updates: %q", got)
	}
}
