package acp_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// An agent that advertises _meta.steering takes a message for its running
// turn; with no turn it leaves the message to the client. One that does
// not advertise it cannot steer.
func TestSteer(t *testing.T) {
	plain, _, _ := start(t, &recorder{})
	if plain.CanSteer() {
		t.Error("an agent without _meta.steering can steer")
	}

	r := &recorder{} // never answers: the "wait" turn stays open
	dir := t.TempDir()
	c, err := acp.Start(acp.Options{Command: acptest.Command(), Args: acptest.Args(),
		Env: append(acptest.Env(), acptest.SteerEnv+"=1"), Dir: dir, Handler: r})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if !c.CanSteer() {
		t.Fatal("_meta.steering.supported not read")
	}
	s, err := c.NewSession(ctx, acp.NewSessionRequest{Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	sid := s.SessionID
	msg := []acp.ContentBlock{acp.TextBlock("this way")}
	if out, err := c.Steer(ctx, sid, msg); err != nil || out != acp.SteerPromptRequired {
		t.Fatalf("steer with no turn: %q %v", out, err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("wait")})
		done <- err
	}()
	for {
		r.mu.Lock()
		n := len(r.perms)
		r.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if out, err := c.Steer(ctx, sid, msg); err != nil || out != acp.SteerInjected {
		t.Fatalf("steer into the turn: %q %v", out, err)
	}
	if got := r.text(acp.UpdateAgentMessage); !strings.Contains(got, "steered: this way") {
		t.Errorf("the agent got %q", got)
	}
	_ = c.Cancel(sid)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
