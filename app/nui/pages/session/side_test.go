package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// The slash menu has Paddock's /btw first, marked as Paddock's; an agent
// command of the same name gives way to it.
func TestSlashBtw(t *testing.T) {
	cmds := slashCommands("/", []client.Command{{Name: "btw", Description: "the agent's own"}, {Name: "review"}})
	if len(cmds) != 2 || cmds[0].Name != "btw" || cmds[0].Description == "the agent's own" || cmds[1].Name != "review" {
		t.Fatalf("commands %+v", cmds)
	}
	if got := slashCommands("/b", nil); len(got) != 1 || got[0].Name != "btw" {
		t.Errorf("/b: %+v", got)
	}
	for in, want := range map[string]string{"/btw how far?": "how far?", "/btw": "", " /btw\nwhy? ": "why?"} {
		if q, ok := btwQuestion(in); !ok || q != want {
			t.Errorf("btwQuestion(%q) = %q %v", in, q, ok)
		}
	}
	for _, in := range []string{"/btwx", "btw why", "/review"} {
		if _, ok := btwQuestion(in); ok {
			t.Errorf("btwQuestion(%q) is a side question", in)
		}
	}
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	typeDraft(t, tt, "/")
	if !tt.HasText("/btw") || !tt.HasText("Paddock") {
		t.Errorf("no /btw in the slash menu: %q", tt.Texts())
	}
}

// sideTime is how long the sample takes to answer a side question in
// these tests (1.5 s by default).
const sideTime = 50 * time.Millisecond

// sideAnswered waits for the mock's side thread to have n answers, then
// lets the page show them.
func sideAnswered(t *testing.T, m *sample.Mock, tt *ui.Tester, id string, n int) *client.SideThread {
	t.Helper()
	for i := 0; i < 400; i++ {
		st, _ := m.Side(t.Context(), id)
		got := 0
		if st != nil {
			for _, it := range st.Items {
				if it.Kind == "agent" {
					got++
				}
			}
		}
		if st != nil && got >= n && !st.Busy {
			tt.Frame()
			tt.Frame()
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no side answer %d", n)
	return nil
}

func agentText(st *client.SideThread) string {
	for i := len(st.Items) - 1; i >= 0; i-- {
		if st.Items[i].Kind == "agent" {
			return st.Items[i].Text
		}
	}
	return ""
}

// "/btw question" asks on the side: the panel opens beside the
// conversation, the answer shows there, the conversation is untouched;
// Insert quotes the answer in the composer, closing keeps the side thread
// (a dot on the button), Continue makes it a fork and opens it.
func TestBtwPanel(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	m.SetTurnTime(sideTime)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	before := detail(t, m, "a-lead")
	typeDraft(t, tt, "/btw how far along is it?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	if !st.btwOpen.Peek() || sideIsOver(t, tt) || st.comp.text.Peek() != "" {
		t.Fatalf("the panel: open=%v over=%v, draft %q", st.btwOpen.Peek(), sideIsOver(t, tt), st.comp.text.Peek())
	}
	if !tt.HasText("Close side question") || !tt.HasText("how far along is it?") {
		t.Errorf("no side panel with the question: %q", tt.Texts())
	}
	side := sideAnswered(t, m, tt, "a-lead", 1)
	answer := agentText(side)
	if !tt.HasText(strings.SplitN(answer, ".", 2)[0]) {
		t.Errorf("the answer does not show: %q", tt.Texts())
	}
	// The read it did is a closed fold.
	if !tt.HasText("Read the conversation so far") {
		t.Errorf("no read-only tool: %q", tt.Texts())
	}
	after := detail(t, m, "a-lead")
	if len(after.Items) != len(before.Items) || after.Agent.Turns != before.Agent.Turns {
		t.Fatalf("the conversation changed: %d → %d items", len(before.Items), len(after.Items))
	}
	for _, it := range after.Items {
		if it.Text == "how far along is it?" {
			t.Fatal("the side question is in the conversation")
		}
	}

	for _, label := range []string{"Copy", "Insert into the conversation", "Continue as its own conversation"} {
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || button.Offscreen {
			t.Fatalf("no visible %q button in the side panel", label)
		}
		assertHoverBox(t, tt, button.Bounds, label)
	}

	// Insert: a quote in the composer, nothing sent.
	if err := tt.Click("Insert into the conversation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.HasPrefix(st.comp.text.Peek(), "> ") || !strings.Contains(st.comp.text.Peek(), strings.SplitN(answer, "\n", 2)[0]) {
		t.Errorf("composer %q", st.comp.text.Peek())
	}
	if n := len(detail(t, m, "a-lead").Items); n != len(before.Items) {
		t.Error("Insert sent something")
	}

	// A second question in the panel's own input continues the thread.
	if err := tt.Click("Ask a side question"); err != nil {
		t.Fatal(err)
	}
	tt.Type("and the tests?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	side = sideAnswered(t, m, tt, "a-lead", 2)
	if side.Questions != 2 || !tt.HasText("and the tests?") {
		t.Errorf("second question: %+v", side)
	}

	// Closed, the side thread stays: the button has its dot.
	if err := tt.Click("Close side question"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.btwOpen.Peek() || !tt.HasText("Side question") {
		t.Fatal("the panel did not close")
	}
	if _, ok := tt.Find("Has a side thread"); !ok {
		t.Error("no dot on the button")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	tt.Frame()
	if !st.btwOpen.Peek() || !tt.HasText("and the tests?") {
		t.Fatalf("⌘⇧B did not open it again: %q", tt.Texts())
	}

	// Continue: a fork, opened, the side thread gone.
	if err := tt.Click("Continue as its own conversation"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	path := a.Router.Path()
	fork := strings.TrimPrefix(path, "/session/")
	if fork == path || fork == "a-lead" {
		t.Fatalf("not on the fork: %s", path)
	}
	if fd := detail(t, m, fork); fd.Agent.ParentID != "a-lead" {
		t.Errorf("fork %+v", fd.Agent)
	}
	if s, _ := m.Side(t.Context(), "a-lead"); s != nil {
		t.Error("the side thread stays after Continue")
	}
}

// Clear ends the side thread.
func TestBtwClear(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	m.SetTurnTime(sideTime)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Side question"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Ask a side question"); err != nil {
		t.Fatal(err)
	}
	tt.Type("what is left?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	sideAnswered(t, m, tt, "a-lead", 1)
	if err := tt.Click("Clear"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if s, _ := m.Side(t.Context(), "a-lead"); s != nil {
		t.Error("Clear kept the side thread")
	}
	if tt.HasText("what is left?") {
		t.Errorf("the panel still shows it: %q", tt.Texts())
	}
}

// echoes says whether the question just asked still shows by itself, the
// thread not having it.
func echoes(t *testing.T, a *nui.App) bool {
	b := stateOf(a, "a-lead").btw
	q, side := b.pending.Peek(), showing(t, a, "a-lead").side.Value()
	return q.text != "" && (side == nil || questions(side.Items) <= q.before)
}

// sideIsOver says whether the side question lies over the conversation's
// composer rather than beside it.
func sideIsOver(t *testing.T, tt *ui.Tester) bool {
	t.Helper()
	side, ok := tt.AccessByRole(ui.RoleTextField, "Ask a side question")
	if !ok {
		t.Fatalf("no side question: %q", tt.Texts())
	}
	for _, x := range tt.AccessAll() {
		if x.Name == "Send a message" && x.UnclippedBounds.X+x.UnclippedBounds.W < side.Bounds.X {
			return false
		}
	}
	return true
}

// A narrow window has the panel over the conversation (a drawer).
func TestBtwNarrow(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 900, 800)
	tt.Frame()
	openSide(stateOf(a, "a-lead"))
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Ask a side question") || !sideIsOver(t, tt) {
		t.Errorf("narrow: not over the conversation: %q", tt.Texts())
	}
}

// coldSide is a Hub whose new side thread's agent is still starting: it
// took the question, and none of the thread's events are in yet.
type coldSide struct {
	*sample.Mock
	asked bool
}

func (s *coldSide) AskSide(ctx context.Context, id string, in client.PromptInput) (string, error) {
	s.asked = true
	return id + "-side", nil
}

func (s *coldSide) Side(ctx context.Context, id string) (*client.SideThread, error) {
	if !s.asked {
		return nil, nil
	}
	return &client.SideThread{SessionID: id + "-side", Parent: id, Status: client.StatusStarting, Questions: 1}, nil
}

// The question shows in the panel at once, with Answering…, before the
// side thread has said anything; its own item takes its place when it
// comes.
func TestBtwShowsTheQuestionAtOnce(t *testing.T) {
	var src *coldSide
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { src = &coldSide{Mock: m}; return src }, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	typeDraft(t, tt, "/btw what is it doing?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !src.asked {
		t.Fatal("not asked")
	}
	if !tt.HasText("what is it doing?") || !tt.HasText("Answering…") {
		t.Fatalf("no question and waiting state at once: %q", tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("what is it doing?") || !tt.HasText("Answering…") {
		t.Fatalf("the question went before the thread had it: %q", tt.Texts())
	}
	st := pageStateOf(a).states["a-lead"]
	if st.btw.pending.Peek() != (asked{"what is it doing?", 0}) {
		t.Fatalf("pending %+v", st.btw.pending.Peek())
	}
}

// The same question asked again shows again at once, though the thread's
// last question already reads the same; the echo goes when the thread has
// the new one.
func TestBtwSameQuestionTwice(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	m.SetTurnTime(sideTime)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	typeDraft(t, tt, "/btw how far?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	sideAnswered(t, m, tt, "a-lead", 1)
	st := pageStateOf(a).states["a-lead"]
	if echoes(t, a) {
		t.Fatalf("still pending after the thread had it: %+v", st.btw.pending.Peek())
	}
	typeDraft(t, tt, "/btw how far?")
	tt.Key(0, ui.KeyEnter)
	if st.btw.pending.Peek() != (asked{"how far?", 1}) {
		t.Fatalf("second ask: pending %+v", st.btw.pending.Peek())
	}
	sideAnswered(t, m, tt, "a-lead", 2)
	if echoes(t, a) {
		t.Errorf("the echo stayed: %+v", st.btw.pending.Peek())
	}
	n := 0
	for _, s := range tt.Texts() {
		if s == "how far?" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("the question shows %d times, want 2: %q", n, tt.Texts())
	}
}

// failSide refuses side questions.
type failSide struct{ *sample.Mock }

func (failSide) AskSide(ctx context.Context, id string, in client.PromptInput) (string, error) {
	return "", errors.New("the agent could not start")
}

// A refused question leaves no echo: it goes back to the input.
func TestBtwRefusedQuestion(t *testing.T) {
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { return failSide{m} }, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	typeDraft(t, tt, "/btw why?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	if echoes(t, a) || st.btw.draft.Peek() != "why?" || st.btw.err.Peek() == "" || tt.HasText("Answering…") {
		t.Fatalf("pending %+v draft %q err %q: %q", st.btw.pending.Peek(), st.btw.draft.Peek(), st.btw.err.Peek(), tt.Texts())
	}
}
