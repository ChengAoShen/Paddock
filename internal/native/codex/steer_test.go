package codex

import (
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

// A steer is turn/steer on the running turn, with the turn's id as the
// precondition; without a turn nothing is sent and the client is told to
// prompt.
func TestSteer(t *testing.T) {
	setup(t)
	c := newClient(t)
	var init acp.InitializeResponse
	c.call("initialize", acp.InitializeRequest{ProtocolVersion: 1}, &init)
	if init.Meta == nil || init.Meta.Steering == nil || !init.Meta.Steering.Supported {
		t.Fatalf("initialize does not advertise steering: %+v", init.Meta)
	}
	sid := c.newSession(nil)
	if res := c.steer(sid, "too early"); res.Outcome != acp.SteerPromptRequired {
		t.Fatalf("steer with no turn = %+v", res)
	}
	done := make(chan error, 1)
	go func() {
		_, err := c.prompt(sid, "wait")
		done <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c.mu.Lock()
		started := messages(c.updates) == "waiting"
		c.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("turn never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if res := c.steer(sid, "go left"); res.Outcome != acp.SteerInjected {
		t.Fatalf("steer = %+v", res)
	}
	want := `waiting steer={"expectedTurnId":"turn-1","input":[{"text":"go left","type":"text"}],"threadId":"thr-new"}`
	c.mu.Lock()
	got := messages(c.updates)
	c.mu.Unlock()
	if got != want {
		t.Fatalf("codex got\n  %s\nwant\n  %s", got, want)
	}
	if err := c.conn.Notify("session/cancel", acp.CancelNotification{SessionID: sid}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// The turn is over: Codex refuses, and the steer falls back to a prompt.
	if res := c.steer(sid, "too late"); res.Outcome != acp.SteerPromptRequired {
		t.Fatalf("steer after the turn = %+v", res)
	}
	c.take()
	if res, err := c.prompt(sid, "too late"); err != nil || res.StopReason != acp.StopEndTurn {
		t.Fatalf("prompt after a refused steer = %+v, %v", res, err)
	}
	if got := messages(c.take()); !strings.Contains(got, "echo: too late") {
		t.Fatalf("after fallback: %q", got)
	}
}
