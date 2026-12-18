package claudebridge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/claudetui"
	"paddock/internal/translate"
)

func quickQuestions(t *testing.T) {
	t.Helper()
	old := claudetui.QuestionSettle
	claudetui.QuestionSettle = 300 * time.Millisecond
	t.Cleanup(func() { claudetui.QuestionSettle = old })
}

func askedFile() string { return filepath.Join(os.Getenv("HOME"), ".claude", "asked") }

func serveAs(b *Bridge, session, model, say string) *Reply {
	ctx := WithCaller(context.Background(), Caller{Session: session})
	req := translate.MsgRequest{Model: model, Messages: []translate.Message{{Role: "user", Content: text(say)}}}
	return b.Serve(ctx, Turn{Model: model, Req: req})
}

// noKeys says nothing was typed into the fake's question.
func noKeys(t *testing.T) {
	t.Helper()
	if k, err := os.ReadFile(askedFile() + ".keys"); err == nil {
		t.Fatalf("keys typed into the question: %q", k)
	}
}

// A question Claude Code asks before its prompt is the person's: the turn
// fails at once with the bridge's question error (not retried, no -p),
// the question is listed with its numbered options, a turn of another
// session on the account fails the same way without another process, and
// the option picked is pressed by its number; the account's next turn
// runs.
func TestQuestionGoesToThePerson(t *testing.T) {
	needTUI(t)
	quickQuestions(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_ASK=before")
	rep := serveAs(b, "s1", "m", "hi")
	body := readAll(t, rep)
	if rep.Status != 400 || !strings.Contains(body, claudetui.AskedMark) || rep.Header.Get("X-Should-Retry") != "false" || rep.Header.Get(QuestionHeader) == "" {
		t.Fatalf("%d %v %s", rep.Status, rep.Header, body)
	}
	if !IsQuestion([]byte(body)) {
		t.Fatal("IsQuestion")
	}
	qs := b.Questions()
	if len(qs) != 1 {
		t.Fatalf("%+v", qs)
	}
	q := qs[0]
	if q.ID != rep.Header.Get(QuestionHeader) || len(q.Options) != 2 || q.Options[0].Label != "Yes, move it" || q.Options[1].N != 2 ||
		!strings.Contains(q.Message, "Move your history") || strings.Contains(q.Message, "Enter to confirm") || q.Told["s1"].IsZero() {
		t.Fatalf("%+v", q)
	}
	// another session on the account: told the same question, no new process
	rep = serveAs(b, "s2", "m2", "hello")
	if body := readAll(t, rep); rep.Status != 400 || rep.Header.Get(QuestionHeader) != q.ID {
		t.Fatalf("%d %s", rep.Status, body)
	}
	if qs := b.Questions(); len(qs) != 1 || qs[0].Told["s2"].IsZero() {
		t.Fatalf("%+v", qs)
	}
	if n := len(b.runs); n != 0 {
		t.Fatalf("%d runs while the account waits", n)
	}
	noKeys(t)
	if err := b.Answer(q.ID, 1); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(askedFile()); string(got) != "1" {
		t.Fatalf("pressed %q", got)
	}
	noKeys(t)
	if qs := b.Questions(); len(qs) != 0 {
		t.Fatalf("still listed: %+v", qs)
	}
	if err := b.Answer(q.ID, 1); !errors.Is(err, ErrNoQuestion) {
		t.Fatalf("answered twice: %v", err)
	}
	body = readAll(t, serveAs(b, "s1", "m", "hi again"))
	if !strings.Contains(body, "mode=tui") {
		t.Fatalf("after the answer: %s", body)
	}
}

// A question drawn over the prompt between turns is the person's too.
func TestQuestionBetweenTurns(t *testing.T) {
	needTUI(t)
	quickQuestions(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_ASK=between")
	ctx := WithCaller(context.Background(), Caller{Session: "s1"})
	first := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, Messages: []translate.Message{{Role: "user", Content: text("hi")}}}
	body := readAll(t, b.Serve(ctx, Turn{Model: "m", Req: first}))
	if !strings.Contains(body, "mode=tui") {
		t.Fatalf("%s", body)
	}
	time.Sleep(300 * time.Millisecond) // the question is drawn as the turn ends; the next message comes later
	req := translate.MsgRequest{Model: "m", Tools: []translate.Tool{echoTool}, Messages: []translate.Message{{Role: "user", Content: text("hi")},
		{Role: "assistant", Content: text(replyOf(body))}, {Role: "user", Content: text("next")}}}
	rep := b.Serve(ctx, Turn{Model: "m", Req: req})
	if body := readAll(t, rep); rep.Status != 400 || !IsQuestion([]byte(body)) {
		t.Fatalf("%d %s", rep.Status, body)
	}
	qs := b.Questions()
	if len(qs) != 1 || len(qs[0].Options) != 2 {
		t.Fatalf("%+v", qs)
	}
	b.mu.Lock()
	n := len(b.runs)
	b.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d runs listed while the question waits: letGo would make no room", n)
	}
	noKeys(t)
	if err := b.Answer(qs[0].ID, 2); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(askedFile()); string(got) != "2" {
		t.Fatalf("pressed %q", got)
	}
}

// When the screen shows another question than the one recorded, an answer
// presses nothing, says so, and the process ends: the account isn't held.
func TestQuestionChangedPressesNothing(t *testing.T) {
	needTUI(t)
	quickQuestions(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_ASK=before", "FAKE_ASK_FLIP=1")
	rep := serveAs(b, "s1", "m", "hi")
	readAll(t, rep)
	qs := b.Questions()
	if rep.Status != 400 || len(qs) != 1 {
		t.Fatalf("%d %+v", rep.Status, qs)
	}
	time.Sleep(2 * time.Second) // the fake draws another question
	if err := b.Answer(qs[0].ID, 1); !errors.Is(err, claudetui.ErrQuestionChanged) {
		t.Fatalf("answer: %v", err)
	}
	if _, err := os.Stat(askedFile()); err == nil {
		t.Fatal("an option was pressed")
	}
	noKeys(t)
	if qs := b.Questions(); len(qs) != 0 {
		t.Fatalf("still listed: %+v", qs)
	}
}

// A question with no numbered rows is shown as its words, and can only be
// dismissed: its process ends, nothing typed.
func TestQuestionWithoutOptionsIsDismissed(t *testing.T) {
	needTUI(t)
	quickQuestions(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_ASK=before", "FAKE_ASK_PLAIN=1")
	readAll(t, serveAs(b, "s1", "m", "hi"))
	qs := b.Questions()
	if len(qs) != 1 || len(qs[0].Options) != 0 || !strings.Contains(qs[0].Text, "Move your history") {
		t.Fatalf("%+v", qs)
	}
	if err := b.Answer(qs[0].ID, 1); err == nil {
		t.Fatal("answered a question without options")
	}
	if err := b.Dismiss(qs[0].ID); err != nil {
		t.Fatal(err)
	}
	noKeys(t)
	if qs := b.Questions(); len(qs) != 0 {
		t.Fatalf("still listed: %+v", qs)
	}
}

// A bridge that closes (a Hub restart) drops its questions; the next one
// starts with none, and the account is asked again on its next turn.
func TestQuestionDroppedOnClose(t *testing.T) {
	needTUI(t)
	quickQuestions(t)
	b := newFakeMode(t, 2, ModeInteractive, "FAKE_ASK=before")
	readAll(t, serveAs(b, "s1", "m", "hi"))
	if len(b.Questions()) != 1 {
		t.Fatal("no question")
	}
	b.Close()
	if qs := b.Questions(); len(qs) != 0 {
		t.Fatalf("%+v", qs)
	}
	b2 := New(b.opt)
	t.Cleanup(b2.Close)
	if qs := b2.Questions(); len(qs) != 0 {
		t.Fatalf("%+v", qs)
	}
	rep := serveAs(b2, "s1", "m", "hi")
	if readAll(t, rep); rep.Status != 400 || len(b2.Questions()) != 1 {
		t.Fatalf("not asked again: %d", rep.Status)
	}
	noKeys(t)
}

func TestParseQuestion(t *testing.T) {
	msg, opts := claudetui.ParseQuestion(" Switch?\n\n ❯ 1. Yes\n   2. No, exit\n\n Enter to confirm · Esc to cancel")
	if msg != "Switch?" || len(opts) != 2 || opts[1].Label != "No, exit" {
		t.Fatalf("%q %+v", msg, opts)
	}
	if _, opts := claudetui.ParseQuestion("Pick\n 1. a\n 3. c"); opts != nil {
		t.Fatalf("not one after another: %+v", opts)
	}
	if _, opts := claudetui.ParseQuestion("Pick\n 1. only"); opts != nil {
		t.Fatalf("one option: %+v", opts)
	}
}

// An answer naming an option the question hasn't is refused with the
// question still listed: never off the list, even for a moment.
func TestAnswerChecksTheOptionFirst(t *testing.T) {
	b := &Bridge{asking: map[string]*asked{"acct": {q: Question{ID: "q1", Account: "acct", Options: []claudetui.Option{{N: 1}}}}}}
	if err := b.Answer("q1", 3); err == nil || errors.Is(err, ErrNoQuestion) {
		t.Fatalf("answer 3: %v", err)
	}
	if b.asking["acct"] == nil {
		t.Fatal("the question left the list")
	}
	if err := b.Answer("q2", 1); !errors.Is(err, ErrNoQuestion) {
		t.Fatalf("unknown question: %v", err)
	}
}
