package claudebridge

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/translate"
)

// More conversations than places, each with a tool round trip: every one
// is served, waiting its turn in line (its run let go while its agent runs
// the tool, when room is short, and its result told to a new run), none
// answered with an error. The waits are reported as queued (Caller).
// RoomWait is kept above a fake interactive run's start (about 0.7s): a
// line that waits on starting runs alone is not stuck.
func TestLineServesMoreConversationsThanPlaces(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		const places, convs = 2, 6
		b := newRoomFake(t, places, mode, 200*time.Millisecond)
		b.opt.RoomWait = 5 * time.Second
		var mu sync.Mutex
		queued, waitedMost := 0, time.Duration(0)
		onQueue := func() func() {
			since := time.Now()
			mu.Lock()
			queued++
			mu.Unlock()
			return func() {
				mu.Lock()
				waitedMost = max(waitedMost, time.Since(since))
				mu.Unlock()
			}
		}
		start := time.Now()
		var wg sync.WaitGroup
		errs := make(chan string, convs*2)
		for i := range convs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx := WithCaller(context.Background(), Caller{Session: fmt.Sprint("s", i), Queued: onQueue})
				req := toolTurn(fmt.Sprint("c", i))
				rep := b.Serve(ctx, Turn{Model: "m", Req: req})
				body := readAll(t, rep)
				if rep.Status != 200 || !strings.Contains(body, `"stop_reason":"tool_use"`) {
					errs <- fmt.Sprintf("c%d's call: %d %s", i, rep.Status, body)
					return
				}
				time.Sleep(500 * time.Millisecond) // the agent runs the tool
				rep = b.Serve(ctx, Turn{Model: "m", Req: answered(req, fmt.Sprint("pong-c", i))})
				body = readAll(t, rep)
				if rep.Status != 200 || strings.Contains(body, "event: error") || !strings.Contains(body, "message_stop") {
					errs <- fmt.Sprintf("c%d's result: %d %s", i, rep.Status, body)
				}
			}()
		}
		wg.Wait()
		close(errs)
		for e := range errs {
			t.Error(e)
		}
		mu.Lock()
		defer mu.Unlock()
		if queued == 0 {
			t.Fatal("no request waited in line")
		}
		t.Logf("%d conversations on %d places done in %s; %d waits in line, the longest %s (RoomWait %s)",
			convs, places, time.Since(start).Round(time.Millisecond), queued, waitedMost.Round(time.Millisecond), b.opt.RoomWait)
	})
}

// A client that gives up while in line leaves it: its answer is the
// cancel's, not busy, and it is no longer in line.
func TestLineLeftOnCancel(t *testing.T) {
	b := newRoomFake(t, 1, ModePrint, time.Hour)
	b.opt.RoomWait = time.Hour
	a := toolTurn("alpha")
	if body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a})); !strings.Contains(body, `"stop_reason":"tool_use"`) {
		t.Fatalf("reply %s", body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("waits in line")}}}
	rep := b.Serve(ctx, Turn{Model: "m", Req: req})
	if body := readAll(t, rep); rep.Status == 200 || IsBusy([]byte(body)) {
		t.Fatalf("%d %s", rep.Status, body)
	}
	b.mu.Lock()
	n := len(b.line)
	b.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d still in line", n)
	}
}

// A conversation that is over (stopped, cancelled, handed off) frees its
// run's place at once (Drop by its session): its run waiting on tool
// results, then one idle for its next turn. Another session's run stays.
func TestDropFreesTheConversationsPlace(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newRoomFake(t, 2, mode, time.Hour)
		b.opt.RoomWait = time.Hour
		in := func(s string) context.Context { return WithCaller(context.Background(), Caller{Session: s}) }
		for _, s := range []string{"sA", "sB"} {
			if body := readAll(t, b.Serve(in(s), Turn{Model: "m", Req: toolTurn(s)})); !strings.Contains(body, `"stop_reason":"tool_use"`) {
				t.Fatalf("reply %s", body)
			}
		}
		if n := b.Drop("nobody"); n != 0 {
			t.Fatalf("dropped %d of no session", n)
		}
		if n := b.Drop("sA"); n != 1 {
			t.Fatalf("dropped %d, want sA's waiting run", n)
		}
		start := time.Now()
		req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, Messages: []translate.Message{{Role: "user", Content: text("a new conversation")}}}
		ctx, cancel := context.WithTimeout(in("sC"), 5*time.Second)
		defer cancel()
		rep := b.Serve(ctx, Turn{Model: "m", Req: req})
		if body := readAll(t, rep); rep.Status != 200 || !strings.Contains(body, "turn=1") {
			t.Fatalf("new conversation: %d %s", rep.Status, body)
		}
		t.Logf("the new conversation had sA's place %s after the drop", time.Since(start).Round(time.Millisecond))
		// sC's run is idle now: dropping sC ends it too; sB's still waits
		if n := b.Drop("sC"); n != 1 {
			t.Fatalf("dropped %d, want sC's idle run", n)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			busy, w, idle, dying := b.count()
			if busy == 0 && w == 1 && idle == 0 && dying == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("runs busy %d waiting %d idle %d dying %d, want sB's waiting alone", busy, w, idle, dying)
			}
			time.Sleep(20 * time.Millisecond)
		}
		rep = b.Serve(in("sB"), Turn{Model: "m", Req: answered(toolTurn("sB"), "pong-sB")})
		if body := readAll(t, rep); !strings.Contains(body, "tool said: ") || !strings.Contains(body, "pong-sB") {
			t.Fatalf("sB's result: %s", body)
		}
	})
}

// The default cap: half of physical memory over a run's measured cost,
// within [minRuns, maxRuns]; config max_runs overrides it.
func TestDefaultMaxRuns(t *testing.T) {
	const gib = 1 << 30
	for _, c := range []struct {
		mem  uint64
		want int
	}{{0, 8}, {gib, minRuns}, {4 * gib, 6}, {8 * gib, 12}, {16 * gib, 25}, {32 * gib, 51}, {64 * gib, maxRuns}, {512 * gib, maxRuns}} {
		if got := maxRunsFor(c.mem); got != c.want {
			t.Errorf("%d GiB: %d, want %d", c.mem/gib, got, c.want)
		}
	}
	t.Logf("this machine: %d GiB, %d runs", physicalMemory()/gib, DefaultMaxRuns())
	if b := New(Options{}); b.opt.MaxRuns != DefaultMaxRuns() || cap(b.slots) != b.opt.MaxRuns {
		t.Fatalf("New: %d", b.opt.MaxRuns)
	}
	if b := New(Options{MaxRuns: 3}); b.opt.MaxRuns != 3 {
		t.Fatalf("max_runs 3: %d", b.opt.MaxRuns)
	}
}
