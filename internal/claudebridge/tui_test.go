package claudebridge

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"paddock/internal/claudetui"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/translate"
)

func needTUI(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake interactive claude needs a Unix terminal")
	}
}

// syncBuf is a log the runs write to from their goroutines.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func logTo(b *Bridge) *syncBuf {
	buf := &syncBuf{}
	b.opt.Log = slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return buf
}

func onlyRun(t *testing.T, b *Bridge) *run {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.runs) != 1 {
		t.Fatalf("%d runs", len(b.runs))
	}
	for r := range b.runs {
		return r
	}
	return nil
}

func TestInteractiveRunIsTheTUI(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, "") // the default
	req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, System: translate.SystemPrompt{{Type: "text", Text: "be brief"}},
		Messages: []translate.Message{{Role: "user", Content: text("/not a command\nsecond line")}}}
	var mu sync.Mutex
	var limits []claudeauth.Limit
	rep := b.Serve(context.Background(), Turn{Model: "m", Req: req, OnLimits: func(ls []claudeauth.Limit) { mu.Lock(); limits = append(limits, ls...); mu.Unlock() }})
	body := readAll(t, rep)
	if rep.Status != 200 || !strings.Contains(body, "mode=tui") || !strings.Contains(body, `second line`) {
		t.Fatalf("%d %s", rep.Status, body)
	}
	r := onlyRun(t, b)
	p := r.proc.(*tuiProc)
	args, err := os.ReadFile(filepath.Join(p.projects, "work", p.sid+".args"))
	if err != nil {
		t.Fatal(err)
	}
	a := strings.Split(string(args), "\n")
	for _, gone := range []string{"-p", "--dangerously-skip-permissions", "--no-session-persistence", "--input-format", "--verbose"} {
		if slices.Contains(a, gone) {
			t.Errorf("interactive run given %s: %q", gone, a)
		}
	}
	for _, want := range []string{"--permission-mode", "mcp__paddock", "--session-id", "--system-prompt-file", "--no-chrome"} {
		if !slices.Contains(a, want) {
			t.Errorf("interactive run not given %s: %q", want, a)
		}
	}
	mu.Lock()
	found := false
	for _, l := range limits {
		found = found || l.Kind == "five_hour" && l.Used == 25 && l.ResetsAt.UTC().Year() == 2100
	}
	mu.Unlock()
	if !found {
		t.Errorf("the tap's headers told no window: %+v", limits)
	}
	// the run ends with its session gone: Paddock resumes none
	r.kill()
	select {
	case <-r.dead:
	case <-time.After(10 * time.Second):
		t.Fatal("the run didn't end")
	}
	if m, _ := filepath.Glob(filepath.Join(p.projects, "*", p.sid+"*")); len(m) != 0 {
		t.Fatalf("session left: %v", m)
	}
}

// An interactive mode that fails to start falls back to -p, says so in
// the account's RunMode, and isn't tried again on that Claude Code version
// for a while; a new version is tried at once.
func TestInteractiveFallsBackToPrint(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_TUI_FAIL=1", "FAKE_VERSION=2.1.340")
	log := logTo(b)
	const fellBack = "didn't start; running claude -p"
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	if !strings.Contains(body, "turn=1") || strings.Contains(body, "mode=tui") {
		t.Fatalf("%s", body)
	}
	if r := onlyRun(t, b); r.tui {
		t.Fatal("the run is the interactive mode's")
	}
	if !strings.Contains(log.String(), fellBack) {
		t.Fatalf("fallback not logged: %s", log.String())
	}
	m, ok := b.RunModeOf("")
	if !ok || m.Mode != ModePrint || m.Version != "2.1.340" || !strings.Contains(m.Why, "didn't start") || m.Note() == "" {
		t.Fatalf("run mode %+v %q", m, m.Note())
	}
	// the account runs -p for a while, without trying again
	req2 := translate.MsgRequest{Model: "m2", Messages: []translate.Message{{Role: "user", Content: text("another")}}}
	readAll(t, b.Serve(context.Background(), Turn{Model: "m2", Req: req2}))
	if n := strings.Count(log.String(), fellBack); n != 1 {
		t.Fatalf("tried the interactive mode %d times", n)
	}
	if m2, _ := b.RunModeOf(""); m2.Mode != ModePrint || m2.Why != m.Why {
		t.Fatalf("second run's mode %+v", m2)
	}
	// another Claude Code version is tried again
	b.opt.Env = append(b.opt.Env, "FAKE_VERSION=2.1.341")
	req3 := translate.MsgRequest{Model: "m3", Messages: []translate.Message{{Role: "user", Content: text("third")}}}
	readAll(t, b.Serve(context.Background(), Turn{Model: "m3", Req: req3}))
	if n := strings.Count(log.String(), fellBack); n != 2 {
		t.Fatalf("a new version: tried the interactive mode %d times in all", n)
	}
}

// fakeClock sets the bridge's clock for a test, to move by hand.
func fakeClock(t *testing.T) *time.Time {
	t.Helper()
	at := time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC)
	old := claudetui.Clock
	claudetui.Clock = func() time.Time { return at }
	t.Cleanup(func() { claudetui.Clock = old })
	return &at
}

// Each failure of an account's interactive mode keeps it on -p longer: 1,
// 2, 5, then 10 minutes; a new Claude Code version starts the count again,
// as does a reply the interactive mode gives.
func TestInteractiveBackoff(t *testing.T) {
	now := fakeClock(t)
	b := New(Options{})
	var got []time.Duration
	for range 6 {
		got = append(got, b.tuiFailed("acct", "2.1.341", whyStalled))
	}
	want := []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 10 * time.Minute, 10 * time.Minute}
	if !slices.Equal(got, want) {
		t.Fatalf("backoff %v, want %v", got, want)
	}
	if b.tuiResting("acct", "2.1.341") != whyStalled || b.tuiResting("acct", "2.1.342") != "" || b.tuiResting("other", "2.1.341") != "" {
		t.Fatal("resting: only the account, on its version")
	}
	*now = now.Add(10*time.Minute + time.Second)
	if b.tuiResting("acct", "2.1.341") != "" {
		t.Fatal("still resting after its time")
	}
	if d := b.tuiFailed("acct", "2.1.342", whyStalled); d != time.Minute {
		t.Fatalf("a new version's first failure: %s", d)
	}
	b.tuiWorked("acct")
	if d := b.tuiFailed("acct", "2.1.342", whyStalled); d != time.Minute {
		t.Fatalf("after a reply: %s", d)
	}
}

// An account whose interactive mode failed runs -p for a minute, is tried
// again after it, and once it gives a reply a failure rests it a minute
// again, not longer.
func TestInteractiveTriedAgainAfterBackoff(t *testing.T) {
	needTUI(t)
	now := fakeClock(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_TUI_FAIL=1", "FAKE_VERSION=2.1.341")
	log := logTo(b)
	const fellBack = "didn't start; running claude -p"
	serve := func(say string) string {
		req := translate.MsgRequest{Model: "m-" + say, Messages: []translate.Message{{Role: "user", Content: text(say)}}}
		return readAll(t, b.Serve(context.Background(), Turn{Model: req.Model, Req: req}))
	}
	serve("one")
	*now = now.Add(50 * time.Second)
	serve("two")
	if n := strings.Count(log.String(), fellBack); n != 1 {
		t.Fatalf("tried %d times within the minute", n)
	}
	// it works again: tried after the minute, and its reply is interactive
	b.opt.Env = append(b.opt.Env, "FAKE_TUI_FAIL=0")
	*now = now.Add(15 * time.Second)
	if body := serve("three"); !strings.Contains(body, "mode=tui") {
		t.Fatalf("not tried again after a minute: %s", body)
	}
	if m, _ := b.RunModeOf(""); m.Mode != ModeInteractive {
		t.Fatalf("run mode %+v", m)
	}
	if b.tuiResting("", "2.1.341") != "" {
		t.Fatal("a reply of the interactive mode didn't clear its failures")
	}
	if d := b.tuiFailed("", "2.1.341", whyStalled); d != time.Minute {
		t.Fatalf("a failure after a reply rests %s", d)
	}
}

// A Claude Code that loads no tap (2.1.339 and later ignore BUN_OPTIONS)
// still runs interactive, its replies told whole from the transcript.
func TestInteractiveWithoutTap(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_NO_TAP=1", "FAKE_VERSION=2.1.340")
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	for _, want := range []string{"mode=tui", "event: message_start", `"stop_reason":"end_turn"`, `"output_tokens":5`, "event: message_stop"} {
		if !strings.Contains(body, want) {
			t.Fatalf("no %s in %s", want, body)
		}
	}
	if strings.Contains(body, "fallback_credit") {
		t.Fatalf("Claude Code's own usage field told: %s", body)
	}
	if r := onlyRun(t, b); !r.tui {
		t.Fatal("the run is -p")
	}
	m, ok := b.RunModeOf("")
	if !ok || m.Mode != ModeInteractive || m.Streaming || m.Why != whyNoTap || m.Note() != "" {
		t.Fatalf("run mode %+v", m)
	}
}

func TestInteractiveTrustAnswered(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_TRUST=1")
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	if !strings.Contains(body, "mode=tui") {
		t.Fatalf("%s", body)
	}
}

func pngTurn(model, say string) translate.MsgRequest {
	return translate.MsgRequest{Model: model, Messages: []translate.Message{{Role: "user", Content: translate.Content{
		{Type: "text", Text: say}, {Type: "image", Source: &translate.ImageSource{Type: "base64", MediaType: "image/png", Data: "iVBORw0KGgo="}}}}}}
}

// An image is pasted into the interactive mode as the path of a file it is
// written to, which the prompt takes as the image: the turn stays
// interactive, and the file is gone once the message is sent.
func TestInteractiveImagePasted(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_NO_TAP=1")
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: pngTurn("m", "what is this")}))
	if !strings.Contains(body, "mode=tui") || !strings.Contains(body, "images=1") {
		t.Fatalf("%s", body)
	}
	r := onlyRun(t, b)
	if left, _ := filepath.Glob(filepath.Join(r.tmp, "image-*")); len(left) != 0 {
		t.Fatalf("images left: %v", left)
	}
	// the conversation's next turn with an image goes on in the same run
	req := pngTurn("m", "what is this")
	req.Messages = append(req.Messages, translate.Message{Role: "assistant", Content: text(replyOf(body))},
		pngTurn("m", "and this").Messages[0])
	body = readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	if !strings.Contains(body, "turn=2") || !strings.Contains(body, "images=1") {
		t.Fatalf("next turn: %s", body)
	}
	if m, _ := b.RunModeOf(""); m.Mode != ModeInteractive {
		t.Fatalf("run mode %+v", m)
	}
}

// An image the prompt doesn't take runs that turn again as -p, and only
// that turn: the account's next image is pasted again (no account-wide
// downgrade), and its turns without images stay interactive.
func TestInteractiveImageNotTakenGoesToPrint(t *testing.T) {
	needTUI(t)
	old := claudetui.PasteWait
	claudetui.PasteWait = time.Second
	t.Cleanup(func() { claudetui.PasteWait = old })
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_NO_TAP=1", "FAKE_NO_IMAGE=1")
	log := logTo(b)
	ctx := WithCaller(context.Background(), Caller{Session: "s1"})
	body := readAll(t, b.Serve(ctx, Turn{Model: "m", Req: pngTurn("m", "what is this")}))
	if strings.Contains(body, "mode=tui") || !strings.Contains(body, "turn=1") {
		t.Fatalf("%s", body)
	}
	if !strings.Contains(log.String(), "didn't take an image") {
		t.Fatalf("not logged: %s", log.String())
	}
	if p, ok := b.PrintedFor("s1"); !ok || p.Why != "Claude Code's prompt didn't take the image" {
		t.Fatalf("printed %+v %v", p, ok)
	}
	body = readAll(t, b.Serve(context.Background(), Turn{Model: "m2", Req: pngTurn("m2", "another")}))
	if strings.Contains(body, "mode=tui") || strings.Count(log.String(), "didn't take an image;") != 2 {
		t.Fatalf("the next image wasn't pasted again: %s", body)
	}
	plain := translate.MsgRequest{Model: "m3", Messages: []translate.Message{{Role: "user", Content: text("words only")}}}
	if body = readAll(t, b.Serve(context.Background(), Turn{Model: "m3", Req: plain})); !strings.Contains(body, "mode=tui") {
		t.Fatalf("a turn without images went to -p: %s", body)
	}
	if _, ok := b.PrintedFor(""); ok {
		t.Fatal("a turn without a session kept")
	}
}

// After a turn whose image went to -p, the conversation's next turn
// without an image goes back to the interactive mode; Retry (the person
// asking the interactive mode again) forgets the account's backoff.
func TestPrintTurnThenBackToInteractive(t *testing.T) {
	needTUI(t)
	old := claudetui.PasteWait
	claudetui.PasteWait = time.Second
	t.Cleanup(func() { claudetui.PasteWait = old })
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_NO_TAP=1", "FAKE_NO_IMAGE=1")
	ctx := WithCaller(context.Background(), Caller{Session: "s1"})
	first := pngTurn("m", "what is this")
	first.Tools = []translate.Tool{echoTool}
	body := readAll(t, b.Serve(ctx, Turn{Model: "m", Req: first}))
	if strings.Contains(body, "mode=tui") {
		t.Fatalf("%s", body)
	}
	// the prompt takes images again (a terminal that passes a paste)
	b.opt.Env = slices.DeleteFunc(slices.Clone(b.opt.Env), func(e string) bool { return e == "FAKE_NO_IMAGE=1" })
	next := first
	next.Messages = append(slices.Clone(first.Messages), translate.Message{Role: "assistant", Content: text(replyOf(body))},
		translate.Message{Role: "user", Content: text("and now words")})
	body = readAll(t, b.Serve(ctx, Turn{Model: "m", Req: next}))
	if !strings.Contains(body, "mode=tui") {
		t.Fatalf("the next turn stayed -p: %s", body)
	}
	if !b.RetryInteractive("s1") {
		t.Fatal("no -p turn to retry")
	}
	if b.RetryInteractive("s1") {
		t.Fatal("retried twice")
	}
}

// A message the prompt doesn't send runs that turn again as -p (magpie's
// Unpastable), and only that turn: the account's next turn is interactive.
func TestInteractiveUntakenMessageGoesToPrint(t *testing.T) {
	needTUI(t)
	old := claudetui.SentWait
	claudetui.SentWait = 200 * time.Millisecond
	t.Cleanup(func() { claudetui.SentWait = old })
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_NO_TAP=1", "FAKE_IGNORE=stuck")
	log := logTo(b)
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text("stuck here")}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	if strings.Contains(body, "mode=tui") || !strings.Contains(body, "turn=1") || !strings.Contains(log.String(), "didn't take the message") {
		t.Fatalf("%s\n%s", body, log.String())
	}
	plain := translate.MsgRequest{Model: "m2", Messages: []translate.Message{{Role: "user", Content: text("words")}}}
	if body = readAll(t, b.Serve(context.Background(), Turn{Model: "m2", Req: plain})); !strings.Contains(body, "mode=tui") {
		t.Fatalf("the next turn went to -p: %s", body)
	}
	if m, _ := b.RunModeOf(""); m.Mode != ModeInteractive {
		t.Fatalf("run mode %+v", m)
	}
}

// An image by URL can't be pasted: that turn is -p.
func TestInteractiveURLImageGoesToPrint(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive)
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: translate.Content{
		{Type: "text", Text: "what is this"}, {Type: "image", Source: &translate.ImageSource{Type: "url", URL: "https://example.com/a.png"}}}}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	if strings.Contains(body, "mode=tui") || !strings.Contains(body, "turn=1") {
		t.Fatalf("%s", body)
	}
}

func TestInteractiveLongMessageTyped(t *testing.T) {
	needTUI(t)
	b := newFakeMode(t, 2, ModeInteractive)
	long := strings.Repeat("a fairly long line of words to type\n", 120) + "the end of it"
	req := translate.MsgRequest{Model: "m", Messages: []translate.Message{{Role: "user", Content: text(long)}}}
	body := readAll(t, b.Serve(context.Background(), Turn{Model: "m", Req: req}))
	if !strings.Contains(body, "mode=tui") || !strings.Contains(body, "the end of it") {
		t.Fatalf("%s", body)
	}
}

func TestInteractiveArgs(t *testing.T) {
	got := interactiveArgs([]string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--include-partial-messages",
		"--verbose", "--model", "haiku", "--tools", "", "--dangerously-skip-permissions", "--no-session-persistence", "--effort", "low"}, "sid")
	want := []string{"--model", "haiku", "--tools", "", "--effort", "low", "--permission-mode", "default", "--allowedTools", "mcp__paddock", "--no-chrome", "--session-id", "sid"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestRateLimitInfoFromHeaders(t *testing.T) {
	raw := rateLimitInfo(map[string]string{"anthropic-ratelimit-unified-status": "rejected", "anthropic-ratelimit-unified-reset": "2000000000",
		"anthropic-ratelimit-unified-representative-claim": "five_hour",
		"anthropic-ratelimit-unified-5h-utilization":       "1.0", "anthropic-ratelimit-unified-5h-reset": "2000000000", "anthropic-ratelimit-unified-5h-status": "rejected"})
	var info struct {
		Status        string `json:"status"`
		ResetsAt      int64  `json:"resetsAt"`
		RateLimitType string `json:"rateLimitType"`
	}
	_ = json.Unmarshal(raw, &info)
	ls := ParseLimits(raw)
	if info.Status != "rejected" || info.ResetsAt != 2000000000 || info.RateLimitType != "five_hour" || len(ls) != 1 || ls[0].Used != 100 {
		t.Fatalf("%s %+v", raw, ls)
	}
}

type lines struct{ got []map[string]any }

func (l *lines) emit(v any) {
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	l.got = append(l.got, m)
}

// A stream cut short ends with a message_stop, as -p ends one; a message
// the transcript names whose stream never came is not waited on forever.
func TestTapCutStream(t *testing.T) {
	l := &lines{}
	tp := &tap{on: true, open: map[int]*tapStream{}, ended: map[int]bool{}, started: map[string]bool{}, dropped: map[string]bool{}, out: l}
	for _, s := range []string{`{"s":1,"open":true}`, `{"s":1,"e":{"type":"message_start","message":{"id":"m1"}}}`,
		`{"s":1,"e":{"type":"content_block_start","index":0}}`, `{"s":1,"end":"cut"}`} {
		tp.line([]byte(s))
	}
	last := l.got[len(l.got)-1]
	if ev, _ := last["event"].(map[string]any); ev["type"] != "message_stop" || len(l.got) != 3 {
		t.Fatalf("%v", l.got)
	}
	if !tp.before("m1") || tp.before("m2") {
		t.Fatal("before")
	}
}
