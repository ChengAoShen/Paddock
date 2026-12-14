package claudebridge

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"paddock/internal/translate"
)

func (b *Bridge) onlyEnded(t *testing.T) *suspended {
	t.Helper()
	var s *suspended
	waitFor(t, "a waiting run's session kept", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, x := range b.ended {
			s = x
		}
		return len(b.ended) == 1 && len(b.runs) == 0
	})
	return s
}

// The tool results of a run that ended waiting on them (here kept past
// WaitKeep) go on in a copy of its session cut after the calls, told only
// the results (magpie's keepEnded, branch): each request bringing them, a
// fork too, in a copy of its own. A conversation before the reply other
// than the one the run answered is told it all.
func TestEndedWaitingRunBranches(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive)
	b.opt.WaitKeep = 200 * time.Millisecond
	a := toolTurn("alpha")
	if body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a})); !strings.Contains(body, `"stop_reason":"tool_use"`) {
		t.Fatalf("reply %s", body)
	}
	kept := b.onlyEnded(t)
	if sessionFile(kept.projects, kept.sid) == "" || !kept.ids["toolu_alpha"] {
		t.Fatalf("the session wasn't kept: %+v", kept)
	}
	var sids []string
	for i, result := range []string{"pong", "pong again"} {
		var told resends
		rep := b.Serve(context.Background(), Turn{Model: "m", Req: answered(a, result), OnResend: told.on})
		body := readAll(t, rep)
		if len(told.all()) != 0 || !strings.Contains(body, "[tool result id=toolu_alpha]") || !strings.Contains(body, result) ||
			strings.Contains(body, "conversation_history") {
			t.Fatalf("fork %d: the results weren't told in the kept session (%q): %s", i, told.all(), body)
		}
		r := onlyRun(t, b)
		sid := r.proc.(*tuiProc).sid
		if !r.resumed || sid == kept.sid || slices.Contains(sids, sid) {
			t.Fatalf("fork %d: resumed=%v in %s (kept %s, earlier %q)", i, r.resumed, sid, kept.sid, sids)
		}
		sids = append(sids, sid)
		args, _ := os.ReadFile(filepath.Join(kept.projects, "work", sid+".args"))
		if !slices.Contains(strings.Split(string(args), "\n"), "--resume") {
			t.Fatalf("args %q", args)
		}
		copied, _ := os.ReadFile(sessionFile(kept.projects, sid))
		if !strings.Contains(string(copied), `"id":"toolu_alpha"`) || strings.Contains(string(copied), `"tool_use_id":"toolu_alpha"`) {
			t.Fatalf("the copy isn't cut after the call: %s", copied)
		}
		r.kill()
		waitFor(t, "the fork's run to end", func() bool { b.mu.Lock(); defer b.mu.Unlock(); return len(b.runs) == 0 })
	}
	// another conversation before the reply: not the run's
	other := answered(a, "pong")
	other.Messages[0].Content = text("please use tool as alpha, said otherwise")
	var told resends
	readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: other, OnResend: told.on}))
	if w := told.all(); len(w) != 1 {
		t.Fatalf("another conversation took the kept session: %q", w)
	}
}

// A waiting run let go for room keeps its session for its results.
func TestLetGoWaitingRunBranches(t *testing.T) {
	needTUI(t)
	b := newRoomFake(t, 1, ModeInteractive, 50*time.Millisecond)
	a := toolTurn("alpha")
	readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a}))
	time.Sleep(100 * time.Millisecond)
	other := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("elsewhere")}}}
	readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: other}))
	var told resends
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: answered(a, "pong"), OnResend: told.on}))
	if len(told.all()) != 0 || !strings.Contains(body, "pong") {
		t.Fatalf("the results were told it all (%q): %s", told.all(), body)
	}
}

// A -p run waiting on tool results keeps its session too, branched by -p.
func TestEndedPrintRunBranches(t *testing.T) {
	b := newFake(t, 2)
	b.opt.WaitKeep = 200 * time.Millisecond
	a := toolTurn("alpha")
	readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a}))
	kept := b.onlyEnded(t)
	if !kept.print {
		t.Fatalf("%+v", kept)
	}
	var told resends
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: answered(a, "pong"), OnResend: told.on}))
	if len(told.all()) != 0 || !strings.Contains(body, "[tool result id=toolu_alpha]") || strings.Contains(body, "conversation_history") {
		t.Fatalf("(%q) %s", told.all(), body)
	}
	r := onlyRun(t, b)
	if p, ok := r.proc.(*printProc); !ok || !r.resumed || p.sid == kept.sid {
		t.Fatalf("resumed=%v", r.resumed)
	}
}
