package agentd

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/acp"
)

// askGateway is a gateway whose Claude Code asks a question (while
// asking) and that answers with answerStatus; printed says a turn ran -p.
type askGateway struct {
	asking, printed atomic.Bool
	answerStatus    atomic.Int32
	mu              sync.Mutex
	answers         []string // the bodies posted to the question
	retried         int
}

func newAskGateway(t *testing.T) (*askGateway, *Manager) {
	t.Helper()
	g := &askGateway{}
	g.answerStatus.Store(200)
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/paddock/claude/questions":
			qs := []any{}
			if g.asking.Load() {
				qs = append(qs, map[string]any{"id": "q1", "account_label": "a@x", "text": "Move your history?\n ❯ 1. Yes\n   2. No",
					"message": "Move your history?", "options": []map[string]any{{"n": 1, "label": "Yes"}, {"n": 2, "label": "No"}},
					"told_at": time.Now()})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"questions": qs})
		case r.Method == "POST" && r.URL.Path == "/paddock/claude/questions/q1":
			b, _ := io.ReadAll(r.Body)
			g.mu.Lock()
			g.answers = append(g.answers, strings.TrimSpace(string(b)))
			g.mu.Unlock()
			g.asking.Store(false)
			w.WriteHeader(int(g.answerStatus.Load()))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/printed") && g.printed.Load():
			_ = json.NewEncoder(w).Encode(map[string]any{"account": "a@x", "why": "Claude Code's prompt didn't take the image", "at": time.Now()})
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/retry"):
			g.mu.Lock()
			g.retried++
			g.mu.Unlock()
			g.printed.Store(false)
			_ = json.NewEncoder(w).Encode(map[string]bool{"retried": true})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gw.Close)
	return g, managerWith(t, Options{Home: t.TempDir(), Gateway: gw.URL}, fakeAgent("fake", "Fake"))
}

func (g *askGateway) said() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.answers...)
}

func turnEnd(t *testing.T, m *Manager, ch <-chan Event) map[string]any {
	t.Helper()
	var end map[string]any
	until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventTurnEnd {
			_ = json.Unmarshal(e.Data, &end)
			return true
		}
		return false
	})
	return end
}

// claudeCard waits for the session's card for the pool's Claude Code.
func claudeCard(t *testing.T, m *Manager, session string) Approval {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, a := range m.Approvals() {
			if a.Session == session && a.Question != nil && a.Question.Source == SourceClaudeCode {
				return a
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no card for Claude Code's question")
	return Approval{}
}

// A turn that met a question of the pool's Claude Code ends saying so; the
// question is a card with its options; the person's pick goes to the
// gateway by its number, and the turn goes on by itself, once.
func TestClaudeQuestionCardAnswered(t *testing.T) {
	g, m := newAskGateway(t)
	g.asking.Store(true)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Prompt: &PromptRequest{Text: "hello"}})
	end := turnEnd(t, m, ch)
	if end["error_kind"] != ErrorKindClaudeQuestion || end["question"] != "q1" {
		t.Fatalf("turn_end %v", end)
	}
	a := claudeCard(t, m, meta.ID)
	if a.Type != ApprovalQuestion || !a.Question.Choices || a.Question.Message != "Move your history?" || len(a.Options) != 3 ||
		a.Options[0].OptionID != "1" || a.Options[2].Kind != acp.RejectOnce {
		t.Fatalf("card %+v %+v", a, a.Question)
	}
	// nobody but the person answers it
	if err := AnswerPolicy(a, RoleSecretary, "", acp.AllowOnce); err == nil || !strings.Contains(err.Error(), "Claude Code") {
		t.Fatalf("the secretary may answer it: %v", err)
	}
	if err := m.AnswerWith(context.Background(), a.ID, AnswerRequest{Decision: "accept", Choice: "Yes"}); err != nil {
		t.Fatal(err)
	}
	text := until(t, m, ch, "", isKind(EventTurnEnd))
	if text != "echo: "+ClaudeAnswered {
		t.Fatalf("went on with %q", text)
	}
	if got := g.said(); len(got) != 1 || got[0] != `{"option":1}` {
		t.Fatalf("gateway told %q", got)
	}
	if got, _ := m.Session(meta.ID); got.Turns != 2 {
		t.Fatalf("%d turns", got.Turns)
	}
}

// A question that changed on screen: nothing was pressed, the
// conversation says so, and the turn goes on once (asked again if it is
// still there).
func TestClaudeQuestionChanged(t *testing.T) {
	g, m := newAskGateway(t)
	g.asking.Store(true)
	g.answerStatus.Store(http.StatusConflict)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Prompt: &PromptRequest{Text: "hello"}})
	turnEnd(t, m, ch)
	a := claudeCard(t, m, meta.ID)
	if err := m.AnswerWith(context.Background(), a.ID, AnswerRequest{Decision: "accept", Choice: "No"}); err != nil {
		t.Fatal(err)
	}
	said := false
	until(t, m, ch, "", func(e Event) bool {
		said = said || e.Kind == EventNotice && strings.Contains(string(e.Data), "nothing was pressed")
		return e.Kind == EventTurnEnd
	})
	if !said {
		t.Fatal("the change was not said")
	}
	if got := g.said(); len(got) != 1 || got[0] != `{"option":2}` {
		t.Fatalf("gateway told %q", got)
	}
}

// Skip dismisses the question: its process ends, nothing pressed, and the
// turn does not go on by itself.
func TestClaudeQuestionDismissed(t *testing.T) {
	g, m := newAskGateway(t)
	g.asking.Store(true)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Prompt: &PromptRequest{Text: "hello"}})
	turnEnd(t, m, ch)
	a := claudeCard(t, m, meta.ID)
	if err := m.AnswerWith(context.Background(), a.ID, AnswerRequest{Decision: "reject_once"}); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", func(e Event) bool { return e.Kind == EventNotice && strings.Contains(string(e.Data), "dismissed") })
	if got := g.said(); len(got) != 1 || got[0] != `{"dismiss":true}` {
		t.Fatalf("gateway told %q", got)
	}
	time.Sleep(300 * time.Millisecond)
	if got, _ := m.Session(meta.ID); got.Turns != 1 {
		t.Fatalf("went on after a dismiss: %d turns", got.Turns)
	}
}

// Bypass does not answer Claude Code's question (PLAN-0.0.23 A7): in a
// session started in bypass, or switched to it while the card waits, nor
// does an allow rule, a delegator or a Bot; only the person.
func TestClaudeQuestionUnderBypass(t *testing.T) {
	g, m := newAskGateway(t)
	db := &memRules{}
	m.SetApprovalRules(db)
	if _, err := m.PutApprovalRule(ApprovalRule{Decision: "allow", Agent: "fake"}); err != nil { // allows everything of the fake
		t.Fatal(err)
	}
	g.asking.Store(true)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Mode: ModeBypass, Prompt: &PromptRequest{Text: "hello"}})
	turnEnd(t, m, ch)
	a := claudeCard(t, m, meta.ID)
	if _, err := m.SetMode(context.Background(), meta.ID, ModeSetRequest{Mode: ModeBypass}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, ok := m.approvalSvc.approval(a.ID); !ok || len(g.said()) != 0 {
		t.Fatalf("answered without the person (gateway told %q)", g.said())
	}
	for _, by := range []string{ByDelegator, RoleSecretary, ByGrant} {
		a.Assignee, a.AssigneeID = AssigneeAgent, "lead"
		if err := AnswerPolicy(a, by, "lead", acp.AllowOnce); err == nil {
			t.Fatalf("%s may answer Claude Code's question", by)
		}
	}
}

// After a restart of agentd the card is gone (the gateway's question went
// with the Hub's bridge).
func TestClaudeQuestionGoneAfterRestart(t *testing.T) {
	g, m := newAskGateway(t)
	g.asking.Store(true)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Prompt: &PromptRequest{Text: "hello"}})
	turnEnd(t, m, ch)
	claudeCard(t, m, meta.ID)
	m.Close()
	m2 := managerWith(t, Options{Home: m.opts.Home, Gateway: m.opts.Gateway}, fakeAgent("fake", "Fake"))
	for _, a := range m2.Approvals() {
		if a.Question != nil && a.Question.Source == SourceClaudeCode {
			t.Fatalf("card after a restart: %+v", a)
		}
	}
}

// A turn the pool's Claude Code ran in Compatible mode is said with why;
// Retry has the gateway try the interactive mode again and sends the turn
// again.
func TestCompatNoticeAndRetry(t *testing.T) {
	g, m := newAskGateway(t)
	g.printed.Store(true)
	meta, ch := create(t, m, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Prompt: &PromptRequest{Text: "hello"}})
	said := ""
	until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventNotice && strings.Contains(string(e.Data), NoteCompat) {
			said = string(e.Data)
		}
		return e.Kind == EventTurnEnd
	})
	if !strings.Contains(said, "This turn ran in Compatible mode") || !strings.Contains(said, "reason: Claude Code's prompt didn't take the image") {
		t.Fatalf("notice %q", said)
	}
	if err := m.RetryInteractive(context.Background(), meta.ID); err != nil {
		t.Fatal(err)
	}
	if text := until(t, m, ch, "", isKind(EventTurnEnd)); text != "echo: hello" {
		t.Fatalf("sent again %q", text)
	}
	g.mu.Lock()
	retried := g.retried
	g.mu.Unlock()
	if retried != 1 {
		t.Fatalf("gateway asked %d times", retried)
	}
	if err := m.RetryInteractive(context.Background(), meta.ID); err != ErrNothingToRetry {
		t.Fatalf("second retry: %v", err)
	}
}
