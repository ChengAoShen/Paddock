package codex

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
)

// calls is what the fake says it was asked: initialize's capabilities and
// the command requests, each "method params".
func (c *client) calls(sid string) []string {
	c.t.Helper()
	c.take()
	if _, err := c.prompt(sid, "calls"); err != nil {
		c.t.Fatal(err)
	}
	// The turn's answer can return before its message's update is read:
	// wait for the message (it begins with "caps ").
	var text string
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		text += messages(c.take())
		if strings.HasPrefix(text, "caps ") || time.Now().After(deadline) {
			break
		}
	}
	return strings.Split(text, "\n")
}

// waitFor waits for an update of kind and returns the updates so far.
func (c *client) waitFor(kind string, n int) []acp.SessionNotification {
	c.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c.mu.Lock()
		got := 0
		for _, u := range c.updates {
			if u.Update.Kind == kind {
				got++
			}
		}
		all := append([]acp.SessionNotification(nil), c.updates...)
		c.mu.Unlock()
		if got >= n {
			return all
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("no %d %s in %v", n, kind, summary(all))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The commands are Codex's own (compact, the reviews, goal) and its
// enabled skills; a skill of a command's name gives way.
func TestCommandsAndSkills(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	if _, err := c.prompt(sid, "hello"); err != nil {
		t.Fatal(err)
	}
	us := c.take()
	var names []string
	for _, u := range us {
		if u.Update.Kind == acp.UpdateCommands {
			for _, cmd := range u.Update.Commands {
				names = append(names, cmd.Name)
			}
		}
	}
	if got := strings.Join(names, " "); got != "compact review review-branch review-commit goal pdf" {
		t.Fatalf("commands = %q", got)
	}
	// "/pdf …" is the skill as turn/start input, with the text.
	if _, err := c.prompt(sid, "/pdf summarize report.pdf"); err != nil {
		t.Fatal(err)
	}
	calls := c.calls(sid)
	if calls[0] != `caps {"experimentalApi":true}` {
		t.Errorf("initialize capabilities: %q", calls[0])
	}
	want := []string{
		`skills/list {"cwds":["<the session's directory>"]}`,
		`turn/start input [{"name":"pdf","path":"/skills/pdf/SKILL.md","type":"skill"},{"text":"$pdf summarize report.pdf","type":"text"}]`,
	}
	var got []string
	for _, l := range calls[1:] {
		if !strings.HasPrefix(l, "thread/backgroundTerminals/") {
			got = append(got, l)
		}
	}
	if len(got) != 2 || !strings.HasPrefix(got[0], `skills/list {"cwds":["`) || got[1] != want[1] {
		t.Fatalf("requests:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// /review, /review-branch and /review-commit run review/start inline, as
// a turn of the session; its end is a review_update with what it found,
// and the review Codex says again as a message is not told twice.
func TestReview(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	for _, p := range []string{"/review", "/review-branch main", "/review-commit 1a2b3c4 Fix the parser", "/review look at the error handling"} {
		res, err := c.prompt(sid, p)
		if err != nil || res.StopReason != acp.StopEndTurn {
			t.Fatalf("%s = %+v, %v", p, res, err)
		}
	}
	us := c.take()
	var reviews []acp.Review
	for _, u := range us {
		if u.Update.Kind == acp.UpdateReview {
			var r acp.Review
			_ = json.Unmarshal(u.Update.Raw, &r)
			reviews = append(reviews, r)
		}
	}
	if len(reviews) != 8 {
		t.Fatalf("reviews = %+v", reviews)
	}
	if r := reviews[0]; r.ID != "rv1" || r.Status != "started" || r.Target != "current changes" {
		t.Errorf("started = %+v", r)
	}
	r := reviews[1]
	want := acp.ReviewFinding{Title: "Guard the divisor", Body: "`div` divides by zero\nwhen b is 0.", File: "/w/main.go", Start: 5, End: 7, Priority: "P1"}
	if r.ID != "rv1" || r.Status != "completed" || r.Text != "One issue." || len(r.Findings) != 1 || r.Findings[0] != want {
		t.Errorf("completed = %+v", r)
	}
	if m := messages(us); strings.Contains(m, "Review comment") {
		t.Errorf("the review was said again as a message: %q", m)
	}
	calls := c.calls(sid)[1:]
	wantCalls := []string{
		`review/start {"delivery":"inline","target":{"type":"uncommittedChanges"},"threadId":"thr-new"}`,
		`review/start {"delivery":"inline","target":{"branch":"main","type":"baseBranch"},"threadId":"thr-new"}`,
		`review/start {"delivery":"inline","target":{"sha":"1a2b3c4","title":"Fix the parser","type":"commit"},"threadId":"thr-new"}`,
		`review/start {"delivery":"inline","target":{"instructions":"look at the error handling","type":"custom"},"threadId":"thr-new"}`,
	}
	got := []string{}
	for _, l := range calls {
		if strings.HasPrefix(l, "review/") {
			got = append(got, l)
		}
	}
	if strings.Join(got, "\n") != strings.Join(wantCalls, "\n") {
		t.Fatalf("requests:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(wantCalls, "\n  "))
	}
	// A branch review needs its branch.
	if _, err := c.prompt(sid, "/review-branch"); err == nil {
		t.Error("/review-branch without a branch ran")
	}
}

// /goal sets the goal and waits for the turn Codex starts for it; pause
// and clear go at once (as _session/goal does them, whatever runs); each
// change is a goal_update.
func TestGoal(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	res, err := c.prompt(sid, "/goal ship the parser")
	if err != nil || res.StopReason != acp.StopEndTurn {
		t.Fatalf("goal = %+v, %v", res, err)
	}
	if m := messages(c.take()); m != "pursuing ship the parser" {
		t.Errorf("the goal's turn said %q", m)
	}
	if _, err := c.prompt(sid, "/goal pause"); err != nil {
		t.Fatal(err)
	}
	// Each told before the next is asked: the fake tells it after its answer.
	c.waitFor(acp.UpdateGoal, 1)
	c.call(acp.GoalMethod, acp.GoalRequest{SessionID: sid, Action: "resume"}, nil)
	c.waitFor(acp.UpdateGoal, 2)
	c.call(acp.GoalMethod, acp.GoalRequest{SessionID: sid, Action: "clear"}, nil)
	us := c.waitFor(acp.UpdateGoal, 3)
	var goals []string
	for _, u := range us {
		if u.Update.Kind == acp.UpdateGoal {
			goals = append(goals, string(u.Update.Raw))
		}
	}
	c.take()
	calls := c.calls(sid)[1:]
	want := []string{
		`thread/goal/set {"objective":"ship the parser","origin":"user","status":"active","threadId":"thr-new"}`,
		`thread/goal/set {"origin":"user","status":"paused","threadId":"thr-new"}`,
		`thread/goal/set {"origin":"user","status":"active","threadId":"thr-new"}`,
		`thread/goal/clear {"origin":"user","threadId":"thr-new"}`,
	}
	var got []string
	for _, l := range calls {
		if strings.HasPrefix(l, "thread/goal") {
			got = append(got, l)
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if len(goals) < 3 || !strings.Contains(goals[0], `"status":"paused"`) || goals[len(goals)-1] != `{"goal":null,"sessionUpdate":"goal_update"}` {
		t.Errorf("goal updates = %q", goals)
	}
	if err := c.callErr(acp.GoalMethod, acp.GoalRequest{SessionID: sid, Action: "explode"}, nil); err == nil {
		t.Error("an unknown goal action was taken")
	}
}

// A command still running when the turn ends is a background task, as
// is one more that Codex lists; its output comes as it runs, and
// _session/async_task/stop terminates its process, which ends it stopped.
func TestBackgroundTerminals(t *testing.T) {
	setup(t)
	c := newClient(t)
	sid := c.newSession(nil)
	if _, err := c.prompt(sid, "bg"); err != nil {
		t.Fatal(err)
	}
	us := c.waitFor(acp.UpdateAsyncTaskSpawned, 2)
	var spawned []string
	for _, u := range us {
		if t := u.Update.Task; t != nil && u.Update.Kind == acp.UpdateAsyncTaskSpawned {
			spawned = append(spawned, t.ID+" "+t.Name+" "+t.Command+" "+t.ToolCallID)
		}
	}
	if strings.Join(spawned, ",") != "bg1 npm run dev npm run dev bg1,bg0 tail -f log tail -f log bg0" {
		t.Fatalf("spawned = %q", spawned)
	}
	var res acp.AsyncTaskStopResponse
	c.call(acp.AsyncTaskStopMethod, acp.AsyncTaskStopRequest{SessionID: sid, AsyncTaskID: "bg1"}, &res)
	if !res.Stopped {
		t.Fatalf("stop = %+v", res)
	}
	us = c.waitFor(acp.UpdateAsyncTaskState, 1)
	var end *acp.AsyncTask
	for _, u := range us {
		if u.Update.Kind == acp.UpdateAsyncTaskState {
			end = u.Update.Task
		}
	}
	if end.ID != "bg1" || end.State != acp.TaskStopped || end.Output != "ready\nkilled" {
		t.Errorf("end = %+v", end)
	}
	c.call(acp.AsyncTaskStopMethod, acp.AsyncTaskStopRequest{SessionID: sid, AsyncTaskID: "bg1"}, &res)
	if res.Stopped {
		t.Error("an ended task was stopped again")
	}
	calls := c.calls(sid)[1:]
	want := []string{
		`thread/backgroundTerminals/list {"threadId":"thr-new"}`,
		`thread/backgroundTerminals/terminate {"processId":"p1","threadId":"thr-new"}`,
	}
	var got []string
	for _, l := range calls {
		if strings.HasPrefix(l, "thread/background") {
			got = append(got, l)
		}
	}
	// Each turn's end lists them (the "calls" turn's too, after it says).
	if len(got) < 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("requests:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestParseReview(t *testing.T) {
	text, fs := parseReview("All good.")
	if text != "All good." || fs != nil {
		t.Errorf("no findings: %q %v", text, fs)
	}
	text, fs = parseReview("Two things.\n\nFull review comments:\n\n- [P2] Name it — a/b.go:3\n  why\n\n- No priority — c.go:10-12\n  body\n  more")
	if text != "Two things." || len(fs) != 2 {
		t.Fatalf("%q %+v", text, fs)
	}
	if fs[0] != (acp.ReviewFinding{Title: "Name it", Body: "why", File: "a/b.go", Start: 3, End: 3, Priority: "P2"}) ||
		fs[1] != (acp.ReviewFinding{Title: "No priority", Body: "body\nmore", File: "c.go", Start: 10, End: 12}) {
		t.Errorf("findings = %+v", fs)
	}
}
