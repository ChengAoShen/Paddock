package session

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func boxOf(t *testing.T, tt *ui.Tester) ui.AccessInfo {
	t.Helper()
	n, ok := tt.AccessByRole(ui.RoleTextField, "Send a message")
	if !ok {
		t.Fatalf("no composer in %q", tt.Texts())
	}
	return n
}

// What a person has under way outlives the messages that come in and the
// workspace read again: where they scrolled to, the draft with its caret and
// the focus, attachments, what they opened, the menu open.
func TestRefreshKeepsWhatIsUnderWay(t *testing.T) {
	for _, phone := range []bool{false, true} {
		items := talk(60)
		items = append(items[:len(items)-1:len(items)-1],
			client.Item{ID: "think", Kind: "thought", Time: time.Now(), Duration: 2, Text: "The hidden thought."}, items[len(items)-1])
		a, _ := grown(t, phone, false, func() []client.Item { return items })
		tt := win(t, a, 1440, 900)
		if phone {
			tt = phoneWin(t, a, "a-docs")
		}
		tt.Advance(3 * time.Second)
		news := func(id string) {
			items = append(items, client.Item{ID: id, Kind: "user", Time: time.Now(), Text: "News " + id})
			a.Reload("session:a-docs")
			a.Refresh()
			tt.Advance(2 * time.Second)
		}
		cv := showing(t, a, "a-docs")

		// At the end it is followed.
		news("n1")
		if !cv.list.AtEnd() || !tt.HasText("News n1") {
			t.Errorf("phone=%v: the end is not followed", phone)
		}

		// The draft, its caret in the middle, the focus and a file.
		nuitest.Click(t, tt, "Send a message")
		tt.Type("hello world")
		for range 5 {
			tt.Key(0, ui.KeyLeft)
		}
		cv.st.comp.ats.Add(nui.NewAttachment("notes.txt", []byte("x")))
		tt.Frame()
		news("n2")
		tt.Type("my ")
		if got := draft(a, "a-docs"); got != "hello my world" {
			t.Errorf("phone=%v: the draft is %q after a refresh", phone, got)
		}
		if n := len(attached(a, "a-docs")); n != 1 || !boxOf(t, tt).Focused {
			t.Errorf("phone=%v: %d files, focus %v after a refresh", phone, n, boxOf(t, tt).Focused)
		}

		// An item opened, and the place scrolled up to it.
		cv.list.ScrollTo(40, style.Start)
		tt.Advance(time.Second)
		at, ok := tt.Find("Question 21")
		if !ok || cv.list.AtEnd() {
			t.Fatalf("phone=%v: not scrolled up: %q", phone, tt.Texts())
		}
		news("n3")
		if now, _ := tt.Find("Question 21"); now != at {
			t.Errorf("phone=%v: news moved what is read from %v to %v", phone, at, now)
		}
		cv.list.ScrollToEnd()
		tt.Advance(time.Second)
		thought := textWith(tt, "Thinking")
		if thought == "" {
			t.Fatalf("phone=%v: no thought: %q", phone, tt.Texts())
		}
		nuitest.Click(t, tt, thought)
		nuitest.Want(t, tt, "The hidden thought.")
		news("n4")
		nuitest.Want(t, tt, "The hidden thought.")

		// A menu open stays open.
		nuitest.Click(t, tt, "More")
		was := strings.Join(menuTexts(tt), "|")
		news("n5")
		if now := strings.Join(menuTexts(tt), "|"); was == "" || now != was {
			t.Errorf("phone=%v: the menu was %q, is %q after a refresh", phone, was, now)
		}
		tt.Key(0, ui.KeyEscape)
	}
}

// Text selected in the conversation stays selected as a reply streams in.
func TestRefreshKeepsTheSelection(t *testing.T) {
	items := append(talk(4), client.Item{ID: "u-now", Kind: "user", Time: time.Now(), Text: "go on"},
		client.Item{ID: "a-now", Kind: "agent", Time: time.Now(), Text: "It starts"})
	a, _ := grown(t, false, true, func() []client.Item { return items })
	tt := win(t, a, 1440, 900)
	tt.Advance(3 * time.Second)
	r := find(t, tt, "Answer 3")
	tt.Drag(ui.Point{X: r.X + 1, Y: r.Y + r.H/2}, ui.Point{X: r.X + r.W - 1, Y: r.Y + r.H/2})
	for range 5 {
		items[len(items)-1].Text += " and goes on"
		a.Reload("session:a-docs")
		tt.Frame()
	}
	tt.Key(ui.Super, ui.KeyC)
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, "nswer 3") {
		t.Errorf("the selection was lost: %q", got)
	}
}

// Enter that ends an input method's composition sends nothing; the next one
// sends what it wrote.
func TestEnterWhileComposingSendsNothing(t *testing.T) {
	a, m := newApp(t, "/session/a-docs", false)
	tt := win(t, a, 1440, 900)
	before := len(detail(t, m, "a-docs").Items)
	nuitest.Click(t, tt, "Send a message")
	tt.Compose("nihao", 5)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if n := len(detail(t, m, "a-docs").Items); n != before || stateOf(a, "a-docs").comp.sent.Peek() != nil {
		t.Fatal("Enter in a composition sent the message")
	}
	tt.Type("你好")
	if got := draft(a, "a-docs"); got != "你好" {
		t.Fatalf("the draft is %q", got)
	}
	tt.Key(0, ui.KeyEnter)
	nuitest.Settle(tt)
	if got := draft(a, "a-docs"); got != "" || !tt.HasText("你好") {
		t.Errorf("Enter did not send: draft %q", got)
	}
}

// slowSend is the sample whose Prompt waits for go.
type slowSend struct {
	*sample.Mock
	gate chan struct{}
}

func (s slowSend) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	select {
	case <-s.gate:
		return s.Mock.Prompt(ctx, id, in)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A message shows the moment it is sent, saying so, and in no frame twice,
// from the Hub's answer to its copy coming back.
func TestSentShowsAtOnceAndOnce(t *testing.T) {
	src := slowSend{sample.New(false), make(chan struct{})}
	src.SetTurnTime(time.Minute)
	a, tt, until := asyncApp(t, src, "/session/a-docs")
	until("the conversation", func() bool { return tt.HasText("Send a message") })
	const text = "a message only once"
	times := func() (n int) {
		for _, x := range tt.AccessAll() {
			if x.Name == text && x.Role == ui.RoleText {
				n++
			}
		}
		return n
	}
	nuitest.Click(t, tt, "Send a message")
	tt.Type(text)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if times() != 1 || textWith(tt, "Starting the agent…") == "" || draft(a, "a-docs") != "" {
		t.Fatalf("shown %d times, draft %q: %q", times(), draft(a, "a-docs"), tt.Texts())
	}
	close(src.gate)
	until("the Hub's copy", func() bool {
		if n := times(); n != 1 {
			t.Fatalf("shown %d times on its way", n)
		}
		return stateOf(a, "a-docs").comp.sent.Peek() == nil
	})
	if times() != 1 {
		t.Errorf("shown %d times once there", times())
	}
}

// A message sent while the agent works is in the queue tray from the start:
// never "Sending…" in the conversation first, and in no frame twice or gone.
// Its buttons do nothing until the Hub has it.
func TestQueuedShowsInTheTrayAtOnce(t *testing.T) {
	src := slowSend{sample.New(false), make(chan struct{})}
	src.SetTurnTime(time.Hour)
	a, tt, until := asyncApp(t, src, "/session/a-docs")
	until("the conversation", func() bool { return tt.HasText("Send a message") })
	if err := src.Mock.Prompt(t.Context(), "a-docs", client.PromptInput{Text: "first thing"}); err != nil {
		t.Fatal(err)
	}
	a.Reload("session:a-docs")
	until("the turn", func() bool { _, ok := tt.Find("Queue"); return ok || tt.HasText("first thing") })
	const text = "a message that waits"
	times := func() (n int) {
		for _, x := range tt.AccessAll() {
			if x.Name == text && x.Role == ui.RoleText {
				n++
			}
		}
		return n
	}
	nuitest.Click(t, tt, "Send a message")
	tt.Type(text)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if times() != 1 || !tt.HasText("Queued") || tt.HasText("Sending…") {
		t.Fatalf("on its way: shown %d times: %q", times(), tt.Texts())
	}
	nuitest.Click(t, tt, "Remove")
	tt.Frame()
	if times() != 1 {
		t.Fatal("Remove acted on a message the Hub does not have")
	}
	close(src.gate)
	until("the Hub's copy", func() bool {
		if n := times(); n != 1 || tt.HasText("Sending…") {
			t.Fatalf("shown %d times on its way: %q", n, tt.Texts())
		}
		return stateOf(a, "a-docs").comp.sent.Peek() == nil
	})
	if times() != 1 || len(detail(t, src.Mock, "a-docs").Queue) != 1 {
		t.Errorf("shown %d times once there", times())
	}
}

// One that did not go leaves the tray and says why in the conversation.
func TestQueuedNotSent(t *testing.T) {
	fail, tries := false, 0
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { m.SetTurnTime(time.Hour); return refusing{m, &fail, &tries} }, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	send := func(s string) {
		typeDraft(t, tt, s)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
	}
	send("first thing")
	fail = true
	send("second thing")
	if !tt.HasText("Not sent: the Hub is not reachable") || !tt.HasText("second thing") || tt.HasText("Queued") {
		t.Fatalf("refused: %q", tt.Texts())
	}
	fail = false
	nuitest.Click(t, tt, "Retry")
	tt.Frame()
	tt.Frame()
	if tt.HasText("Not sent") || !tt.HasText("Queued") || !tt.HasText("second thing") {
		t.Fatalf("after Retry: %q", tt.Texts())
	}
}

// late is a source where conversation a-docs cannot be read until it is
// there, as the Hub answers the start of one before its list has it.
type late struct {
	*sample.Mock
	there *atomic.Bool
}

func (s late) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	if id == "a-docs" && !s.there.Load() {
		return nil, errors.New("no session " + id)
	}
	return s.Mock.Session(ctx, id)
}

// A conversation just started shows that it loads until it can be read,
// never that it is not found; one that is not there says so in the end, with
// a way on, and shows when it can be read after all.
func TestNewConversationLoadsUntilItIsThere(t *testing.T) {
	src := late{sample.New(false), new(atomic.Bool)}
	_, tt, until := asyncApp(t, src, "/session/a-docs")
	until("the workspace", func() bool { return tt.HasText("Coordinator") || tt.HasText("Passkey sign-in for the web app") })
	never := func() {
		if tt.HasText("Conversation not found") {
			t.Fatalf("a new conversation is not found: %q", tt.Texts())
		}
	}
	for n := 0; n < 30; n++ {
		tt.Advance(100 * time.Millisecond)
		never()
	}
	src.there.Store(true)
	until("the conversation", func() bool { tt.Advance(100 * time.Millisecond); never(); return tt.HasText("Send a message") })
}

func TestMissingConversationSaysSo(t *testing.T) {
	a, tt, until := asyncApp(t, sample.New(false), "/session/a-nowhere")
	until("not found", func() bool { tt.Advance(100 * time.Millisecond); return tt.HasText("Conversation not found") })
	nuitest.Want(t, tt, "Try again")
	nuitest.Click(t, tt, "Conversations")
	if got := a.Router.Path(); got != "/sessions" {
		t.Errorf("Conversations went to %s", got)
	}
}

// Edit on a queued message takes it out of the queue and back into the
// composer; sent again it is there once.
func TestQueuedMessageEdits(t *testing.T) {
	a, m, tt := working(t, "a-backend", false)
	typeDraft(t, tt, "look at the tests")
	tt.Key(0, ui.KeyEnter)
	nuitest.Settle(tt)
	if got := queued(detail(t, m, "a-backend")); got != "look at the tests" {
		t.Fatalf("queued %q", got)
	}
	nuitest.Want(t, tt, "Send now", "Edit", "Remove")
	nuitest.Click(t, tt, "Edit")
	if got := queued(detail(t, m, "a-backend")); got != "" || draft(a, "a-backend") != "look at the tests" {
		t.Fatalf("Edit left the queue %q, the draft %q", got, draft(a, "a-backend"))
	}
	nuitest.Click(t, tt, "Send a message")
	tt.Key(ui.Cmd, ui.KeyRight)
	tt.Type(" too")
	tt.Key(0, ui.KeyEnter)
	nuitest.Settle(tt)
	if got := queued(detail(t, m, "a-backend")); got != "look at the tests too" {
		t.Errorf("queued %q", got)
	}
}
