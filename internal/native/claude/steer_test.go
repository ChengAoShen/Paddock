package claude

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
)

func (c *client) steer(sid, text string) acp.SteeringResponse {
	c.t.Helper()
	var res acp.SteeringResponse
	c.call(acp.SteeringMethod, acp.SteeringRequest{SessionID: sid, Prompt: []acp.ContentBlock{acp.TextBlock(text)}}, &res)
	return res
}

// running starts a prompt and waits for its "Working".
func (c *client) running(sid, text string) chan string {
	c.t.Helper()
	done := make(chan string, 1)
	go func() {
		stop, err := c.prompt(sid, acp.TextBlock(text))
		if err != nil {
			stop = "error: " + err.Error()
		}
		done <- stop
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(c.text(), "Working") {
		if time.Now().After(deadline) {
			c.t.Fatal("turn never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return done
}

func ended(t *testing.T, done chan string) string {
	t.Helper()
	select {
	case stop := <-done:
		return stop
	case <-time.After(10 * time.Second):
		t.Fatal("prompt did not return")
		return ""
	}
}

// A steer is a user message on the child's stdin with priority "next",
// written while the turn runs; the turn is the one prompt.
func TestSteer(t *testing.T) {
	c := newClient(t)
	var init acp.InitializeResponse
	c.call("initialize", acp.InitializeRequest{ProtocolVersion: 1}, &init)
	if init.Meta == nil || init.Meta.Steering == nil || !init.Meta.Steering.Supported {
		t.Fatalf("initialize does not advertise steering: %+v", init.Meta)
	}
	s := c.newSession(t.TempDir())
	if res := c.steer(s.SessionID, "too early"); res.Outcome != acp.SteerPromptRequired || res.Reason != "noRunningTurn" {
		t.Fatalf("steer with no turn = %+v", res)
	}
	done := c.running(s.SessionID, "steer")
	if res := c.steer(s.SessionID, "go left"); res.Outcome != acp.SteerInjected {
		t.Fatalf("steer = %+v", res)
	}
	if stop := ended(t, done); stop != acp.StopEndTurn {
		t.Fatalf("stop = %q", stop)
	}
	want := `steered: {"message":{"content":[{"text":"go left","type":"text"}],"role":"user"},"origin":{"kind":"human"},"parent_tool_use_id":null,"priority":"next","session_id":"` + s.SessionID + `","type":"user"}`
	// Each user line carries a uuid of its own, which the replay names.
	got := regexp.MustCompile(`,"uuid":"[0-9a-f-]{36}"`).ReplaceAllString(c.text(), "")
	if got != "Working"+want {
		t.Fatalf("claude read\n  %s\nwant\n  Working%s", got, want)
	}
	// A second prompt while one runs is still refused: steering is its own
	// request.
	c.take()
	done = c.running(s.SessionID, "steer")
	if _, err := c.prompt(s.SessionID, acp.TextBlock("second")); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second prompt: %v", err)
	}
	c.steer(s.SessionID, "x")
	ended(t, done)
}

// Claude Code may end the turn before it reads the steered message, and
// answers it in a turn of its own right after: the prompt stays open for
// that one too.
func TestSteerReadAfterTheTurn(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	done := c.running(s.SessionID, "late")
	if res := c.steer(s.SessionID, "and this"); res.Outcome != acp.SteerInjected {
		t.Fatalf("steer = %+v", res)
	}
	if stop := ended(t, done); stop != acp.StopEndTurn {
		t.Fatalf("stop = %q", stop)
	}
	if got := c.text(); !strings.Contains(got, "then: ") || !strings.Contains(got, "and this") {
		t.Fatalf("the prompt ended before the steered message was answered: %q", got)
	}
	// The session goes on with turns of its own.
	c.take()
	if stop, err := c.prompt(s.SessionID, acp.TextBlock("ping")); err != nil || stop != acp.StopEndTurn || c.text() != "echo: ping" {
		t.Fatalf("after: %q %v %q", stop, err, c.text())
	}
}

// The same when the turn was interrupted: the message Claude had not read
// runs next, in the same prompt.
func TestSteerThenCancel(t *testing.T) {
	c := newClient(t)
	s := c.newSession(t.TempDir())
	done := c.running(s.SessionID, "halt")
	c.steer(s.SessionID, "after the stop")
	if err := c.conn.Notify("session/cancel", acp.CancelNotification{SessionID: s.SessionID}); err != nil {
		t.Fatal(err)
	}
	if stop := ended(t, done); stop != acp.StopEndTurn {
		t.Fatalf("stop = %q", stop)
	}
	if got := c.text(); !strings.Contains(got, "then: ") || !strings.Contains(got, "after the stop") {
		t.Fatalf("text %q", got)
	}
}
