package claudebridge

import (
	"bufio"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/translate"
)

// serveIn answers req within wait, failing the test on a reply that
// doesn't end: a run waiting on a call no reply told (Claude Code 2.1.340
// without its tap) waited for ever.
func serveIn(t *testing.T, b *Bridge, req translate.MsgRequest, wait time.Duration) (string, translate.Content, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	rep := b.Serve(ctx, Turn{Model: req.Model, Req: req})
	body := readAll(t, rep)
	blocks, stop := replyBlocks(body)
	if rep.Status != 200 || stop == "" {
		t.Fatalf("no whole reply in %s (%d): %s", wait, rep.Status, body)
	}
	return body, blocks, stop
}

// withResults is req with the reply's calls made and answered as the agent
// answers them.
func withResults(req translate.MsgRequest, blocks translate.Content) translate.MsgRequest {
	var results translate.Content
	for _, blk := range blocks {
		if blk.Type == "tool_use" {
			res := translate.Content{{Type: "text", Text: "pong-" + blk.ID}}
			results = append(results, translate.Block{Type: "tool_result", ToolUseID: blk.ID, Content: &res})
		}
	}
	req.Messages = append(append([]translate.Message{}, req.Messages...), translate.Message{Role: "assistant", Content: blocks},
		translate.Message{Role: "user", Content: results})
	return req
}

func calls(blocks translate.Content) []string {
	var ids []string
	for _, b := range blocks {
		if b.Type == "tool_use" {
			ids = append(ids, b.Name+"="+b.ID)
		}
	}
	return ids
}

// A Claude Code without its tap writes a message calling the agent's tool
// only once the call is answered: the call tells itself as the reply, the
// result goes back in, the message written late is left out (its usage
// told with the next), and the turn goes on to its answer and a next
// turn's call in the same run.
func TestNoTapCallTellsItself(t *testing.T) {
	needTUI(t)
	for _, think := range []string{"", " think"} {
		t.Run("think="+think, func(t *testing.T) {
			b := newFakeMode(t, 2, modeNoTap)
			req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
				Messages: []translate.Message{{Role: "user", Content: text("use tool" + think)}}}
			body, blocks, stop := serveIn(t, b, req, 10*time.Second)
			if got := calls(blocks); stop != translate.StopToolUse || len(got) != 1 || got[0] != "echo=toolu_fake1" {
				t.Fatalf("stop %s calls %v: %s", stop, got, body)
			}
			if !strings.Contains(body, `"partial_json":"{\"text\":\"ping\"}"`) {
				t.Fatalf("the call's input: %s", body)
			}
			req = withResults(req, blocks)
			body, blocks, stop = serveIn(t, b, req, 10*time.Second)
			if stop != translate.StopEndTurn || len(calls(blocks)) != 0 || !strings.Contains(body, "tool said: pong-toolu_fake1") {
				t.Fatalf("after the result: stop %s: %s", stop, body)
			}
			// the late message's 7 output tokens with this one's 5
			if !strings.Contains(body, `"output_tokens":12`) || !strings.Contains(body, `"input_tokens":10`) || strings.Contains(body, `"input_tokens":20`) {
				t.Fatalf("the left-out message's usage isn't told: %s", body)
			}
			// a second round: the next turn calls again, in the same run
			req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: blocks},
				translate.Message{Role: "user", Content: text("use tool as again" + think)})
			body, blocks, _ = serveIn(t, b, req, 10*time.Second)
			if got := calls(blocks); len(got) != 1 || got[0] != "echo=toolu_again" {
				t.Fatalf("second round: %v %s", got, body)
			}
			req = withResults(req, blocks)
			body, _, _ = serveIn(t, b, req, 10*time.Second)
			if !strings.Contains(body, "tool said: pong-toolu_again") {
				t.Fatalf("second round's answer: %s", body)
			}
			if r := onlyRun(t, b); !r.tui {
				t.Fatal("the run is -p")
			}
		})
	}
}

// Two calls in one message, which Claude Code makes one after the other:
// each tells itself once the one before is answered.
func TestNoTapParallelCalls(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, modeNoTap)
	req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
		Messages: []translate.Message{{Role: "user", Content: text("use tools")}}}
	var got []string
	for round := 0; round < 3; round++ {
		body, blocks, stop := serveIn(t, b, req, 10*time.Second)
		if stop != translate.StopToolUse {
			if !strings.Contains(body, "tool said: pong-toolu_fake1 pong-toolu_fake1_b") {
				t.Fatalf("the answer: %s", body)
			}
			if strings.Join(got, " ") != "echo=toolu_fake1 echo=toolu_fake1_b" {
				t.Fatalf("calls %v", got)
			}
			return
		}
		got = append(got, calls(blocks)...)
		req = withResults(req, blocks)
	}
	t.Fatalf("no answer after %v", got)
}

// The stall the bridge ran as -p (Claude Code 2.1.340 and 2.1.341): the
// first call tells itself, the message is written whole while it waits,
// its second call in it, and the second call is made once the first is
// answered. The message is left out, and its second call tells itself as
// it is made, at once: the interactive run never stalls.
func TestNoTapWrittenSecondCall(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, modeNoTap)
	log := logTo(b)
	req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
		Messages: []translate.Message{{Role: "user", Content: text("use tools written")}}}
	var got []string
	for round := 0; round < 3; round++ {
		start := time.Now()
		body, blocks, stop := serveIn(t, b, req, 8*time.Second)
		if took := time.Since(start); round == 1 && took > 2*time.Second {
			t.Errorf("the second call was told after %s", took)
		}
		if stop != translate.StopToolUse {
			if !strings.Contains(body, "tool said: pong-toolu_fake1 pong-toolu_fake1_b") {
				t.Fatalf("the answer: %s", body)
			}
			if strings.Join(got, " ") != "echo=toolu_fake1 echo=toolu_fake1_b" {
				t.Fatalf("calls %v", got)
			}
			if !strings.Contains(body, `"output_tokens":12`) || !strings.Contains(body, `"input_tokens":10`) || strings.Contains(body, `"input_tokens":20`) {
				t.Fatalf("the left-out message's usage isn't told: %s", body)
			}
			if r := onlyRun(t, b); !r.tui || strings.Contains(log.String(), "stalled") {
				t.Fatalf("the turn went to -p: %s", log.String())
			}
			return
		}
		if round == 1 && !strings.Contains(body, `"partial_json":"{\"text\":\"pong\"}"`) {
			t.Fatalf("the second call's input: %s", body)
		}
		got = append(got, calls(blocks)...)
		req = withResults(req, blocks)
	}
	t.Fatalf("no answer after %v", got)
}

// A call made before its input has streamed (magpie #4611) isn't told
// with no input: its message, written after, tells it whole.
func TestNoTapCallWithoutInput(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, modeNoTap)
	req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
		Messages: []translate.Message{{Role: "user", Content: text("use tool no input")}}}
	body, blocks, stop := serveIn(t, b, req, 8*time.Second)
	if got := calls(blocks); stop != translate.StopToolUse || len(got) != 1 || !strings.Contains(body, `"partial_json":"{\"text\":\"ping\"}"`) {
		t.Fatalf("stop %s calls %v: %s", stop, got, body)
	}
	body, _, _ = serveIn(t, b, withResults(req, blocks), 8*time.Second)
	if !strings.Contains(body, "tool said: pong-toolu_fake1") {
		t.Fatalf("after the result: %s", body)
	}
}

// A call that can't tell itself (no tool_use id given) stalls the
// interactive run: the turn runs again as -p, at once, and the account's
// runs are -p for a while, as its run mode says.
func TestNoTapStalledCallRunsAsPrint(t *testing.T) {
	needTUI(t)
	old := callStall
	callStall = time.Second
	t.Cleanup(func() { callStall = old })
	b := newFakeMode(t, 2, modeNoTap, "FAKE_NO_TOOL_ID=1", "FAKE_VERSION=2.1.340")
	log := logTo(b)
	req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool},
		Messages: []translate.Message{{Role: "user", Content: text("use tool")}}}
	start := time.Now()
	body, blocks, stop := serveIn(t, b, req, 20*time.Second)
	if stop != translate.StopToolUse || len(calls(blocks)) != 1 || time.Since(start) > 15*time.Second {
		t.Fatalf("stop %s after %s: %s", stop, time.Since(start), body)
	}
	if r := onlyRun(t, b); r.tui {
		t.Fatal("the turn wasn't run again as -p")
	}
	if !strings.Contains(log.String(), "stalled on a tool call") {
		t.Fatalf("not logged: %s", log.String())
	}
	m, ok := b.RunModeOf("")
	if !ok || m.Mode != ModePrint || m.Why != whyStalled || m.Note() != NotePrint {
		t.Fatalf("run mode %+v", m)
	}
	req = withResults(req, blocks)
	body, _, _ = serveIn(t, b, req, 10*time.Second)
	if !strings.Contains(body, "pong-toolu_fake1") {
		t.Fatalf("after the result: %s", body)
	}
}

// Claude Code 2.1.340 tells its environment in a system message: the
// folder named there is the agent's, and a -p run works in it. A run
// whose folder isn't the agent's is told it is a scratch folder, and
// never works in the folder holding its own instructions.
func TestRunFolder(t *testing.T) {
	dir := t.TempDir()
	env := "# Environment\nYou have been invoked in the following environment: \n - Primary working directory: " + dir + "\n - Platform: darwin"
	m := translate.MsgRequest{Messages: []translate.Message{{Role: "user", Content: text("hi")}, {Role: "system", Content: text(env)}}}
	if got := clientWorkDir(m); got != filepath.Clean(dir) {
		t.Fatalf("clientWorkDir %q", got)
	}
	if cwdNote(dir, dir) != "" || !strings.Contains(cwdNote("/w", dir), dir) || !strings.Contains(cwdNote("/w", ""), "scratch folder") {
		t.Fatal("cwdNote")
	}
	forModes(t, func(t *testing.T, mode string) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
		b := newFakeMode(t, 2, mode)
		real, _ := filepath.EvalSymlinks(dir)
		m.Model = "m"
		body, _, _ := serveIn(t, b, m, 10*time.Second)
		if mode == ModePrint && !strings.Contains(body, "cwd="+real+" scratch=false") {
			t.Fatalf("a -p run not in the agent's folder: %s", body)
		}
		if mode != ModePrint && !strings.Contains(body, "scratch=true") {
			t.Fatalf("an interactive run not told its folder is a scratch one: %s", body)
		}
		// an agent that names no folder: Paddock's own, never the run's
		b2 := newFakeMode(t, 2, ModePrint)
		plain := translate.MsgRequest{Model: "m2", Messages: []translate.Message{{Role: "user", Content: text("hello")}}}
		body, _, _ = serveIn(t, b2, plain, 10*time.Second)
		own, _ := workDir()
		ownReal, _ := filepath.EvalSymlinks(own)
		if !strings.Contains(body, "cwd="+ownReal+" scratch=true") {
			t.Fatalf("a -p run with no folder of the agent's: %s (own %s)", body, ownReal)
		}
	})
}

func TestNoTapUsageAfterElevenSyntheticReplies(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	p := &tuiProc{outW: writer, owed: map[string]float64{}, told: map[string]bool{}}
	go func() {
		defer writer.Close()
		for range 11 {
			p.told["tool"] = true
			p.whole = &wholeMsg{uses: []string{"tool"}, usage: map[string]any{
				"input_tokens": float64(2), "cache_read_input_tokens": float64(110000),
				"cache_creation_input_tokens": float64(1000), "output_tokens": float64(7),
			}}
			p.endWhole()
		}
		p.whole = &wholeMsg{id: "msg_final", usage: map[string]any{
			"input_tokens": float64(3), "cache_read_input_tokens": float64(117000),
			"cache_creation_input_tokens": float64(3000), "output_tokens": float64(5),
		}}
		p.endWhole()
	}()

	r := &run{events: make(chan event, 4)}
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		r.line(scanner.Bytes())
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(r.events) != 3 {
		t.Fatalf("stream events = %d", len(r.events))
	}
	<-r.events // message_start
	delta := <-r.events
	wire, ok := translate.PeekUsage("anthropic", delta.raw)
	want := translate.Usage{InputTokens: 3, CacheReadInputTokens: 117000, CacheCreationInputTokens: 3000, OutputTokens: 82}
	if !ok || wire != want {
		t.Fatalf("client usage = %+v, want %+v", wire, want)
	}
	body := &replyBody{}
	body.addInput(delta.extraInput)
	want = translate.Usage{InputTokens: 25, CacheReadInputTokens: 1327000, CacheCreationInputTokens: 14000, OutputTokens: 82}
	if got := body.BillingUsage(wire); got != want {
		t.Fatalf("billing usage = %+v, want %+v", got, want)
	}
}
