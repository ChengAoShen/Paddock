package claudebridge

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"paddock/internal/translate"
)

// toolTurn is a conversation whose reply calls the echo tool: its run is
// left waiting on the result. Its call's id is toolu_<name>.
func toolTurn(name string) translate.MsgRequest {
	return translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
		Messages: []translate.Message{{Role: "user", Content: text("please use tool as " + name)}}}
}

// answered is req with the echo call made and its result given.
func answered(req translate.MsgRequest, result string) translate.MsgRequest {
	res := text(result)
	id := "toolu_" + strings.TrimPrefix(req.Messages[0].Content[0].Text, "please use tool as ")
	req.Messages = append(append([]translate.Message{}, req.Messages...),
		translate.Message{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: id, Name: "echo", Input: json.RawMessage(`{"text":"ping"}`)}}},
		translate.Message{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: id, Content: &res}}})
	return req
}

func newRoomFake(t *testing.T, max int, mode string, roomPark time.Duration) *Bridge {
	t.Helper()
	b := newFakeMode(t, max, mode)
	b.opt.RoomWait = 1500 * time.Millisecond
	b.opt.RoomPark = roomPark
	return b
}

func (b *Bridge) count() (busy, waiting, idle, dying int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for r := range b.runs {
		r.mu.Lock()
		switch r.state {
		case stBusy:
			busy++
		case stWaiting:
			waiting++
		case stIdle:
			idle++
		case stDead:
			dying++
		}
		r.mu.Unlock()
	}
	return
}

// Whoever reads a reply's end finds its run parked: waiting after a tool
// call, idle after a turn. The gap after the end is widened, so a run
// parked only after its reply ended is caught every time.
func TestReplyEndsAfterRunParked(t *testing.T) {
	old := endReply
	endReply = func(pw *io.PipeWriter) { pw.Close(); time.Sleep(200 * time.Millisecond) }
	t.Cleanup(func() { endReply = old })
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 2, mode)
		a := toolTurn("alpha")
		if body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a})); !strings.Contains(body, `"stop_reason":"tool_use"`) {
			t.Fatalf("reply %s", body)
		}
		if busy, w, _, _ := b.count(); w != 1 || busy != 0 {
			t.Fatalf("at the reply's end: %d busy, %d waiting; want the run waiting", busy, w)
		}
		if body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: answered(a, "pong")})); !strings.Contains(body, "tool said: ") {
			t.Fatalf("reply %s", body)
		}
		if busy, w, idle, _ := b.count(); idle != 1 || busy+w != 0 {
			t.Fatalf("at the reply's end: %d busy, %d waiting, %d idle; want the run idle", busy, w, idle)
		}
	})
}

// Every place taken by a run waiting on tool results its client will never
// send (a conversation stopped mid-call, a sub agent its lead let go): a
// new conversation takes the smallest-context run's place once it has waited
// RoomPark, and that conversation's results, should they come after all,
// go to a new run told the whole conversation: answered once, no call made
// again.
func TestRoomLetsGoOfLongParkedRun(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newRoomFake(t, 2, mode, 300*time.Millisecond)
		a, c := toolTurn("alpha"), toolTurn("charlie")
		for _, req := range []translate.MsgRequest{a, c} {
			body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
			if !strings.Contains(body, `"stop_reason":"tool_use"`) {
				t.Fatalf("reply %s", body)
			}
		}
		if _, w, _, _ := b.count(); w != 2 {
			t.Fatalf("%d runs waiting, want 2", w)
		}
		b.mu.Lock()
		for r := range b.runs {
			r.mu.Lock()
			// Alpha waited longer but has the larger context.
			if r.lastIDs["toolu_alpha"] {
				r.contextTokens = 10000
			} else {
				r.contextTokens = 100
			}
			r.mu.Unlock()
		}
		b.mu.Unlock()
		// both have waited RoomPark (their own parked time, not a guess)
		deadline := time.Now().Add(10 * time.Second)
		for {
			b.mu.Lock()
			all := len(b.runs) > 0
			for r := range b.runs {
				r.mu.Lock()
				all = all && time.Since(r.parked) > b.opt.RoomPark
				r.mu.Unlock()
			}
			b.mu.Unlock()
			if all {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the runs never waited RoomPark")
			}
			time.Sleep(10 * time.Millisecond)
		}
		start := time.Now()
		req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("a new conversation")}}}
		rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
		body := readAll(t, rep)
		if rep.Status != 200 || !strings.Contains(body, "turn=1") {
			t.Fatalf("new conversation: %d %s", rep.Status, body)
		}
		t.Logf("the new conversation had a place after %s", time.Since(start).Round(time.Millisecond))
		// Charlie had the smaller context. Alpha still waits in its run.
		_, w, _, _ := b.count()
		if w != 1 {
			t.Fatalf("%d runs waiting, want alpha's", w)
		}
		// Charlie's result comes after all: a new run, told the conversation,
		// answers it in words, calling nothing again
		late := answered(c, "pong-charlie")
		rep = b.Serve(context.Background(), Turn{Model: "m", Req: late})
		body = readAll(t, rep)
		if rep.Status != 200 || strings.Contains(body, `"tool_use"`) || !strings.Contains(body, "turn=1") {
			t.Fatalf("charlie's result after its run was let go: %d %s", rep.Status, body)
		}
		// what that run was told: the call once, as made, and its result
		told, _ := json.Marshal(firstPrompt(late))
		if strings.Count(string(told), "[tool call echo id=toolu_charlie") != 1 || !strings.Contains(string(told), `[tool result id=toolu_charlie]\npong-charlie`) {
			t.Fatalf("told %s", told)
		}
		// Alpha's goes on in the run that waited for it
		rep = b.Serve(context.Background(), Turn{Model: "m", Req: answered(a, "pong-alpha")})
		body = readAll(t, rep)
		if rep.Status != 200 || !strings.Contains(body, "tool said: ") || !strings.Contains(body, "pong-alpha") {
			t.Fatalf("alpha's result: %d %s", rep.Status, body)
		}
	})
}

// A run that has waited less than RoomPark keeps its place: a tool that
// answers within it (a read, a command) keeps its run and cache. With no
// place freed and none to let go for RoomWait the bridge is stuck, and the
// new request is told the machine is busy, as routing reads it (IsBusy).
func TestRoomKeepsRecentlyParkedRun(t *testing.T) {
	b := newRoomFake(t, 1, ModePrint, time.Hour)
	a := toolTurn("alpha")
	if body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a})); !strings.Contains(body, `"stop_reason":"tool_use"`) {
		t.Fatalf("reply %s", body)
	}
	start := time.Now()
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("a new conversation")}}}
	rep := b.Serve(context.Background(), Turn{Model: "m", Req: req})
	body := readAll(t, rep)
	if rep.Status != 503 || !IsBusy([]byte(body)) {
		t.Fatalf("%d %s", rep.Status, body)
	}
	if d := time.Since(start); d < b.opt.RoomWait {
		t.Fatalf("answered busy after %s, before RoomWait", d)
	}
	t.Logf("busy after %s: %s", time.Since(start).Round(time.Millisecond), body)
	rep = b.Serve(context.Background(), Turn{Model: "m", Req: answered(a, "pong")})
	if body := readAll(t, rep); !strings.Contains(body, "tool said: ") {
		t.Fatalf("the kept run: %s", body)
	}
}

// A request cancelled mid-turn ends its run, and its place is free at
// once: before its reply began, and while it streamed.
func TestCancelledTurnFreesItsPlace(t *testing.T) {
	for _, what := range []string{"HANG_BEFORE", "HANG_MID"} {
		t.Run(what, func(t *testing.T) {
			b := newRoomFake(t, 1, ModePrint, time.Hour)
			ctx, cancel := context.WithCancel(context.Background())
			req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text(what)}}}
			done := make(chan *Reply, 1)
			go func() { done <- b.Serve(ctx, Turn{Model: "m", Req: req}) }()
			var rep *Reply
			if what == "HANG_MID" {
				rep = <-done // streaming: its message has begun
				if rep.Status != 200 {
					t.Fatalf("%d %s", rep.Status, readAll(t, rep))
				}
			} else {
				time.Sleep(500 * time.Millisecond)
			}
			cancel()
			if rep == nil {
				rep = <-done
			}
			readAll(t, rep)
			start := time.Now()
			req2 := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("next")}}}
			rep2 := b.Serve(context.Background(), Turn{Model: "m", Req: req2})
			if body := readAll(t, rep2); rep2.Status != 200 {
				t.Fatalf("the next request: %d %s", rep2.Status, body)
			}
			t.Logf("the place was free %s after the cancel", time.Since(start).Round(time.Millisecond))
		})
	}
}
