package claudebridge

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/translate"
)

// resends counts what Turn.OnResend is told.
type resends struct {
	mu  sync.Mutex
	why []string
}

func (r *resends) on(why string) { r.mu.Lock(); r.why = append(r.why, why); r.mu.Unlock() }
func (r *resends) all() []string { r.mu.Lock(); defer r.mu.Unlock(); return slices.Clone(r.why) }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited for %s", what)
		}
	}
}

func (b *Bridge) onlySuspended(t *testing.T) *suspended {
	t.Helper()
	var s *suspended
	waitFor(t, "a suspended run", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, x := range b.suspended {
			s = x
		}
		return len(b.suspended) == 1 && len(b.runs) == 0
	})
	return s
}

// first serves a conversation's first turn and returns the request with
// the reply and a next message appended.
func first(t *testing.T, b *Bridge, req translate.MsgRequest, next string) translate.MsgRequest {
	t.Helper()
	rep := b.Serve(context.Background(), Turn{Model: req.Model, Req: req})
	body := readAll(t, rep)
	if rep.Status != 200 || rep.Header.Get(ResendHeader) != "" {
		t.Fatalf("first turn %d %q: %s", rep.Status, rep.Header.Get(ResendHeader), body)
	}
	req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(replyOf(body))},
		translate.Message{Role: "user", Content: text(next)})
	return req
}

func TestIdleRunSuspendedAndResumed(t *testing.T) {
	needTUI(t)
	for _, mode := range []string{ModeInteractive, modeNoTap} {
		t.Run(mode, func(t *testing.T) {
			b := newFakeMode(t, 2, mode)
			b.opt.IdleKeep = 200 * time.Millisecond
			req := translate.MsgRequest{Model: "m", System: translate.SystemPrompt{{Type: "text", Text: "be brief"}},
				Messages: []translate.Message{{Role: "user", Content: text("hi there")}}}
			req = first(t, b, req, "again")
			s := b.onlySuspended(t)
			if sessionFile(s.projects, s.sid) == "" {
				t.Fatal("the suspended session's transcript was removed")
			}
			var told resends
			rep := b.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on})
			body := readAll(t, rep)
			if !strings.Contains(body, "turn=2") || !strings.Contains(body, `said=\"again\"`) || strings.Contains(body, "conversation_history") {
				t.Fatalf("the next turn didn't resume its session: %s", body)
			}
			if w := told.all(); len(w) != 0 || rep.Header.Get(ResendHeader) != "" {
				t.Fatalf("a resumed turn told as resent: %q %q", w, rep.Header.Get(ResendHeader))
			}
			r := onlyRun(t, b)
			if !r.resumed || r.proc.(*tuiProc).sid != s.sid {
				t.Fatalf("run resumed=%v", r.resumed)
			}
			args, _ := os.ReadFile(filepath.Join(s.projects, "work", s.sid+".args"))
			if a := strings.Split(string(args), "\n"); !slices.Contains(a, "--resume") || slices.Contains(a, "--session-id") {
				t.Fatalf("args %q", a)
			}
			// and once more, in the live run
			req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(replyOf(body))},
				translate.Message{Role: "user", Content: text("third")})
			body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
			if !strings.Contains(body, "turn=3") {
				t.Fatalf("%s", body)
			}
		})
	}
}

func TestRunLetGoForRoomIsResumed(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 1, ModeInteractive)
	a := first(t, b, translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, Messages: []translate.Message{{Role: "user", Content: text("one")}}}, "two")
	// another conversation takes the only place: the idle run is let go
	other := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, System: translate.SystemPrompt{{Type: "text", Text: "other"}},
		Messages: []translate.Message{{Role: "user", Content: text("elsewhere")}}}
	if body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: other})); !strings.Contains(body, "turn=1") {
		t.Fatalf("%s", body)
	}
	b.mu.Lock()
	n := len(b.suspended)
	b.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d suspended", n)
	}
	var told resends
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a, OnResend: told.on}))
	if !strings.Contains(body, "turn=2") || !strings.Contains(body, `said=\"two\"`) || len(told.all()) != 0 {
		t.Fatalf("not resumed (%q): %s", told.all(), body)
	}
}

func TestResumeFailingTellsItAll(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_RESUME_FAIL=1")
	b.opt.IdleKeep = 200 * time.Millisecond
	req := first(t, b, translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}, "again")
	s := b.onlySuspended(t)
	var told resends
	rep := b.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on})
	body := readAll(t, rep)
	if !strings.Contains(body, "turn=1") || !strings.Contains(body, "current_turn") {
		t.Fatalf("a new run wasn't told the conversation: %s", body)
	}
	if w := told.all(); !slices.Equal(w, []string{resendUnresumed}) || rep.Header.Get(ResendHeader) != resendUnresumed {
		t.Fatalf("resend %q header %q", w, rep.Header.Get(ResendHeader))
	}
	if sessionFile(s.projects, s.sid) != "" {
		t.Fatal("the session that couldn't be resumed was kept")
	}
}

func TestSuspensionExpires(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive)
	b.opt.IdleKeep = 100 * time.Millisecond
	first(t, b, translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}, "again")
	// Suspended, and kept (SuspendKeep is the default, hours) while the
	// run it came from ends, however long a busy machine takes over that.
	s := b.onlySuspended(t)
	// Then its time is up: suspended longer ago than SuspendKeep, as one
	// taken up again at a start (persist.go), it is let go at the
	// shortest wait.
	b.mu.Lock()
	s.at = time.Now().Add(-b.opt.SuspendKeep)
	b.mu.Unlock()
	b.addSuspended(s)
	waitFor(t, "the suspension to expire", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return len(b.suspended) == 0
	})
	// expire leaves the map first and drops the transcript after it
	waitFor(t, "the expired suspension's transcript to go", func() bool {
		return sessionFile(s.projects, s.sid) == ""
	})
}

func TestSuspendedMatchesItsConversationOnly(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive)
	b.opt.IdleKeep = 100 * time.Millisecond
	req := first(t, b, translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}, "again")
	b.onlySuspended(t)
	// another reply than the run gave: a new run, told it all, says so
	req.Messages[1].Content = text("an answer no run gave")
	var told resends
	rep := b.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on})
	body := readAll(t, rep)
	if !strings.Contains(body, "turn=1") || !slices.Equal(told.all(), []string{resendNoRun}) || rep.Header.Get(ResendHeader) != resendNoRun {
		t.Fatalf("%q %q: %s", told.all(), rep.Header.Get(ResendHeader), body)
	}
	b.mu.Lock()
	n := len(b.suspended)
	b.mu.Unlock()
	if n != 1 {
		t.Fatalf("the suspension was taken by another conversation: %d left", n)
	}
}

func TestFullResendIsTold(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 2, mode)
		var told resends
		// no history: nothing is told again
		rep := b.Serve(context.Background(), Turn{Model: "m", OnResend: told.on,
			Req: translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}})
		readAll(t, rep)
		if len(told.all()) != 0 || rep.Header.Get(ResendHeader) != "" {
			t.Fatalf("a first turn told as resent: %q", told.all())
		}
		req := translate.MsgRequest{Model: "m", Messages: []translate.Message{
			{Role: "user", Content: text("first")}, {Role: "assistant", Content: text("an answer no run gave")},
			{Role: "user", Content: text("second")}}}
		rep = b.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on})
		readAll(t, rep)
		if !slices.Equal(told.all(), []string{resendNoRun}) || rep.Header.Get(ResendHeader) != resendNoRun {
			t.Fatalf("resend %q header %q", told.all(), rep.Header.Get(ResendHeader))
		}
	})
}

func TestResumeArgs(t *testing.T) {
	got := resumeArgs([]string{"--model", "m", "--session-id", "new", "--no-chrome"}, "old")
	if want := []string{"--model", "m", "--no-chrome", "--resume", "old"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

// A -p run keeps its session (--session-id, no --no-session-persistence):
// let go idle, it is suspended, and its conversation's next turn resumes it
// with claude -p --resume, sent the new message only. A -p session is never
// resumed by the interactive mode, and one that can't be resumed is told
// it all by a new run. A run that ends unsuspended leaves no session.
func TestPrintRunSuspendedAndResumed(t *testing.T) {
	b := newFake(t, 1)
	a := first(t, b, translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, Messages: []translate.Message{{Role: "user", Content: text("one")}}}, "two")
	other := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, System: translate.SystemPrompt{{Type: "text", Text: "other"}},
		Messages: []translate.Message{{Role: "user", Content: text("elsewhere")}}}
	readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: other}))
	b.mu.Lock()
	var s *suspended
	for _, x := range b.suspended {
		s = x
	}
	b.mu.Unlock()
	if s == nil || !s.print || sessionFile(s.projects, s.sid) == "" {
		t.Fatalf("the -p run wasn't suspended: %+v", s)
	}
	args, _ := os.ReadFile(filepath.Join(s.projects, "print", s.sid+".args"))
	if a := strings.Split(string(args), "\n"); !slices.Contains(a, "--session-id") || slices.Contains(a, "--no-session-persistence") {
		t.Fatalf("args %q", a)
	}
	// the interactive mode takes no -p session
	b.opt.Mode = ModeInteractive
	if got := b.takeSuspended(Turn{Model: "m", Req: a}, "x", false); got != nil {
		t.Fatal("an interactive turn took a -p session")
	}
	b.opt.Mode = ModePrint
	var told resends
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: a, OnResend: told.on}))
	if !strings.Contains(body, "turn=2") || !strings.Contains(body, `said=\"two\"`) || len(told.all()) != 0 {
		t.Fatalf("not resumed (%q): %s", told.all(), body)
	}
	args, _ = os.ReadFile(filepath.Join(s.projects, "print", s.sid+".args"))
	if a := strings.Split(string(args), "\n"); !slices.Contains(a, "--resume") {
		t.Fatalf("args %q", a)
	}
	// the other conversation's run, let go for this one, ended suspended;
	// this one ends unsuspended and leaves nothing
	r := onlyRun(t, b)
	r.kill()
	waitFor(t, "the run's session to be removed", func() bool { return sessionFile(s.projects, s.sid) == "" })
}

func TestPrintResumeFailingTellsItAll(t *testing.T) {
	b := newFake(t, 1)
	b.opt.Env = append(b.opt.Env, "FAKE_RESUME_FAIL=1")
	a := first(t, b, translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("one")}}}, "two")
	readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: translate.MsgRequest{Model: "m", System: translate.SystemPrompt{{Type: "text", Text: "other"}},
		Messages: []translate.Message{{Role: "user", Content: text("elsewhere")}}}}))
	var told resends
	rep := b.Serve(context.Background(), Turn{Model: "m", Req: a, OnResend: told.on})
	body := readAll(t, rep)
	if rep.Status != 200 || !strings.Contains(body, "current_turn") || !slices.Equal(told.all(), []string{resendUnresumed}) {
		t.Fatalf("%d %q: %s", rep.Status, told.all(), body)
	}
}

// Suspensions outlive the bridge: Close suspends its idle runs and writes
// every suspension to a file, which the next bridge takes up at its first
// turn (magpie's keepShelf, loadShelf): the conversation resumes its
// session rather than being told it all.
func TestSuspendedSurviveRestart(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		state := t.TempDir()
		b := newFakeMode(t, 2, mode)
		b.opt.StateDir = state
		req := first(t, b, translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}, "again")
		b.Close()
		if _, err := os.Stat(filepath.Join(state, "suspended.json")); err != nil {
			t.Fatal(err)
		}
		b2 := New(Options{Binary: b.opt.Binary, Env: b.opt.Env, MaxRuns: 2, Mode: b.opt.Mode, StateDir: state})
		t.Cleanup(b2.Close)
		var told resends
		body := readAll(t, b2.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on}))
		if !strings.Contains(body, "turn=2") || len(told.all()) != 0 {
			t.Fatalf("not resumed after the restart (%q): %s", told.all(), body)
		}
		if _, err := os.Stat(filepath.Join(state, "suspended.json")); err == nil {
			t.Fatal("the file was left to be taken up again")
		}
	})
}

// A one-off ask (no tools, no reply yet) ends its run once answered, its
// session suspended (magpie's shelveOneOff): its place is free at once, and
// a conversation that goes on resumes the session. At most oneOffMost are
// kept, the oldest let go first.
func TestOneOffAskShelved(t *testing.T) {
	forModes(t, func(t *testing.T, mode string) {
		b := newFakeMode(t, 2, mode)
		req := first(t, b, translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("a title, please")}}}, "go on")
		s := b.onlySuspended(t)
		if !s.oneOff {
			t.Fatalf("%+v", s)
		}
		var told resends
		body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req, OnResend: told.on}))
		if !strings.Contains(body, "turn=2") || len(told.all()) != 0 {
			t.Fatalf("not resumed (%q): %s", told.all(), body)
		}
		// the turn after has a reply: its run is kept idle
		if busy, w, idle, _ := b.count(); idle != 1 || busy+w != 0 {
			t.Fatalf("%d busy, %d waiting, %d idle", busy, w, idle)
		}
	})
}

func TestOneOffsAtMost(t *testing.T) {
	b := newFake(t, 1)
	for i := 0; i < oneOffMost+3; i++ {
		b.addSuspended(&suspended{sid: newSessionID(), projects: t.TempDir(), oneOff: true, at: time.Now().Add(time.Duration(i) * time.Second)})
	}
	b.mu.Lock()
	n := len(b.suspended)
	b.mu.Unlock()
	if n != 0 { // no transcript: none is kept
		t.Fatalf("%d kept", n)
	}
	for i := 0; i < oneOffMost+3; i++ {
		s := &suspended{sid: newSessionID(), projects: t.TempDir(), oneOff: i > 0, at: time.Now().Add(time.Duration(i) * time.Second)}
		os.MkdirAll(filepath.Join(s.projects, "p"), 0o700)
		os.WriteFile(filepath.Join(s.projects, "p", s.sid+".jsonl"), []byte("{}\n"), 0o600)
		b.addSuspended(s)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	ones := 0
	for _, s := range b.suspended {
		if s.oneOff {
			ones++
		}
	}
	if ones != oneOffMost || len(b.suspended) != oneOffMost+1 {
		t.Fatalf("%d one-offs of %d", ones, len(b.suspended))
	}
}

// Its words of why come after its output closed: they are waited for.
func TestEndedRunsLastWordsAreHeard(t *testing.T) {
	b := newFake(t, 1)
	r := &run{b: b, events: make(chan event), dead: make(chan struct{}), stderr: &tail{}}
	close(r.events)
	go func() {
		time.Sleep(50 * time.Millisecond)
		_, _ = r.stderr.Write([]byte("No conversation found with session ID: x"))
		close(r.dead)
	}()
	rep := b.stream(context.Background(), r, Turn{Model: "m"})
	if body := readAll(t, rep); !strings.Contains(body, "No conversation found") {
		t.Fatalf("%s", body)
	}
}
