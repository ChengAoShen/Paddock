package acp_test

import (
	"context"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// A turn stopped as it starts ends cancelled even when the agent takes
// the prompt's turn after the cancel came (and dropped it): the cancel is
// told again while the turn goes on. It used to run on for ever (agentd's
// TestPromptAck failed now and then this way).
func TestCancelBeforeTheAgentTakesTheTurn(t *testing.T) {
	dir := t.TempDir()
	c, err := acp.Start(acp.Options{Command: acptest.Command(), Args: acptest.Args(),
		Env: append(acptest.Env(), acptest.LateTurnEnv+"=1"), Dir: dir, Handler: &recorder{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := c.NewSession(ctx, acp.NewSessionRequest{Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	turn, stop := context.WithCancel(ctx)
	done := make(chan *acp.PromptResponse, 1)
	go func() {
		res, err := c.Prompt(turn, s.SessionID, []acp.ContentBlock{acp.TextBlock("wait")})
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	time.Sleep(50 * time.Millisecond) // the prompt is out; the agent has not taken it
	stop()
	select {
	case res := <-done:
		if res == nil || res.StopReason != acp.StopCancelled {
			t.Fatalf("turn ended %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stopped turn went on")
	}
}
