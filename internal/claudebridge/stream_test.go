package claudebridge

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// pumped runs pump on a run fed evs, and returns the reply it wrote and
// the run, or fails when the reply hasn't ended within a few seconds.
func pumped(t *testing.T, evs ...event) (string, *run) {
	t.Helper()
	b := New(Options{MaxRuns: 1})
	r := &run{b: b, events: make(chan event, len(evs)+1)}
	r.state = stBusy
	for _, ev := range evs[1:] {
		r.events <- ev
	}
	pr, pw := io.Pipe()
	go b.pump(context.Background(), r, evs[0], nil, false, pw, &replyBody{PipeReader: pr})
	got := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(pr)
		got <- string(out)
	}()
	select {
	case s := <-got:
		return s, r
	case <-time.After(5 * time.Second):
		t.Fatal("the reply never ended")
		return "", nil
	}
}

func streamed(typ, raw string) event {
	return event{kind: "stream", typ: typ, raw: json.RawMessage(raw)}
}

// A turn Claude Code ended while the reply's message was still open (its
// stream lost its message_delta and message_stop) ends the reply: it was
// skipped, and the reply stayed open for ever, the agent "replying" with
// all its words in.
func TestTurnEndEndsAnOpenReply(t *testing.T) {
	out, r := pumped(t,
		streamed("message_start", `{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":5,"output_tokens":1}}}`),
		streamed("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		streamed("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"All done."}}`),
		streamed("content_block_stop", `{"type":"content_block_stop","index":0}`),
		event{kind: "result", text: "success"},
	)
	if !strings.Contains(out, `"stop_reason":"end_turn"`) || !strings.HasSuffix(strings.TrimSpace(out), `data: {"type":"message_stop"}`) {
		t.Fatalf("reply %s", out)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != stIdle || r.reply != "Alldone." {
		t.Fatalf("run state %d reply %q, want idle with its words", r.state, r.reply)
	}
}

// One whose message_delta came, but not its message_stop, gets the stop
// alone: the stop reason told stays the only one.
func TestTurnEndAfterDeltaSendsOnlyTheStop(t *testing.T) {
	out, _ := pumped(t,
		streamed("message_start", `{"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":5,"output_tokens":1}}}`),
		streamed("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`),
		streamed("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Done."}}`),
		streamed("content_block_stop", `{"type":"content_block_stop","index":0}`),
		streamed("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`),
		event{kind: "result", text: "success"},
	)
	if n := strings.Count(out, "event: message_delta"); n != 1 || !strings.HasSuffix(strings.TrimSpace(out), `data: {"type":"message_stop"}`) {
		t.Fatalf("%d message_delta in reply %s", n, out)
	}
}

// A turn that ended in an error with the message open tells the error.
func TestTurnErrorEndsAnOpenReply(t *testing.T) {
	out, r := pumped(t,
		streamed("message_start", `{"type":"message_start","message":{"id":"msg_1","usage":{}}}`),
		event{kind: "result", err: true, text: "API Error: 500"},
	)
	if !strings.Contains(out, "event: error") || !strings.Contains(out, "API Error: 500") {
		t.Fatalf("reply %s", out)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != stDead {
		t.Fatalf("run state %d, want dead", r.state)
	}
}

// The words of a sign-in that ended are a refused sign-in (401), not a
// failing vendor: the account rests and the Quotas page says why.
func TestStatusOfEndedSignIn(t *testing.T) {
	for _, s := range []string{
		"Failed to authenticate: this login reached its time limit and cannot be renewed. Run `claude auth login` to sign in again",
		"Not logged in · Please run /login",
	} {
		if got := statusOf(s, 500); got != 401 {
			t.Errorf("%q: %d", s, got)
		}
	}
}
