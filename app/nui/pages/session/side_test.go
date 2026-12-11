package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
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
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	typeDraft(t, tt, "/")
	if !tt.HasText("/btw") || !tt.HasText("Paddock") {
		t.Errorf("no /btw in the slash menu: %q", tt.Texts())
	}
}

// sideAnswered waits for the mock's side thread to have n answers, then
// lets the page show them.
func sideAnswered(t *testing.T, m *client.Mock, tt *ui.Tester, id string, n int) *client.SideThread {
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
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	before := detail(t, m, "a-lead")
	typeDraft(t, tt, "/btw how far along is it?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	if !st.btw.open || st.btwFly || st.comp.text != "" {
		t.Fatalf("the panel: open=%v over=%v, draft %q", st.btw.open, st.btwFly, st.comp.text)
	}
	if !tt.HasText("Kept out of the conversation") || !tt.HasText("how far along is it?") {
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
	if !strings.HasPrefix(st.comp.text, "> ") || !strings.Contains(st.comp.text, strings.SplitN(answer, "\n", 2)[0]) {
		t.Errorf("composer %q", st.comp.text)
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
	if st.btw.open || !tt.HasText("Side question") {
		t.Fatal("the panel did not close")
	}
	if _, ok := tt.Find("Has a side thread"); !ok {
		t.Error("no dot on the button")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	tt.Frame()
	if !st.btw.open || !tt.HasText("and the tests?") {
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
	tt := ui.NewTester(a.View, 1440, 900)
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

// A narrow window has the panel over the conversation (a drawer).
func TestBtwNarrow(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 900, 800)
	tt.Frame()
	pageStateOf(a).states["a-lead"].btw.open = true
	tt.Frame()
	tt.Frame()
	if st := pageStateOf(a).states["a-lead"]; !st.btwFly || !tt.HasText("Ask a side question") {
		t.Errorf("narrow: over=%v %q", st.btwFly, tt.Texts())
	}
}

// On a phone the side question is a sheet.
func TestBtwPhoneSheet(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", true)
	tt := ui.NewTester(a.PhoneView("/session/a-lead"), 402, 874)
	tt.Frame()
	if err := tt.Click("Side question"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !pageStateOf(a).states["a-lead"].btw.open || !tt.HasText("Kept out of the conversation") {
		t.Fatalf("no sheet: %q", tt.Texts())
	}
	if err := tt.Click("Ask a side question"); err != nil {
		t.Fatal(err)
	}
	tt.Type("is it stuck?")
	tt.Frame()
	if err := tt.Click("Ask"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	side := sideAnswered(t, m, tt, "a-lead", 1)
	if !tt.HasText("is it stuck?") || !tt.HasText(strings.SplitN(agentText(side), ".", 2)[0]) {
		t.Errorf("phone sheet: %q", tt.Texts())
	}
	_ = nui.T
}

// coldSide is a Hub whose new side thread's agent is still starting: it
// took the question, and none of the thread's events are in yet.
type coldSide struct {
	*client.Mock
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
	a, _ := newAppOn(t, func(m *client.Mock) client.Source { src = &coldSide{Mock: m}; return src }, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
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
	if st.btw.pending == "" || st.btw.pendingAt != 0 {
		t.Fatalf("pending %q at %d", st.btw.pending, st.btw.pendingAt)
	}
}

// The same question asked again shows again at once, though the thread's
// last question already reads the same; the echo goes when the thread has
// the new one.
func TestBtwSameQuestionTwice(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	typeDraft(t, tt, "/btw how far?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	sideAnswered(t, m, tt, "a-lead", 1)
	st := pageStateOf(a).states["a-lead"]
	if st.btw.pending != "" {
		t.Fatalf("still pending after the thread had it: %q", st.btw.pending)
	}
	askSide(&nui.Page{App: a}, st, "how far?")
	if st.btw.pending != "how far?" || st.btw.pendingAt != 1 {
		t.Fatalf("second ask: pending %q at %d", st.btw.pending, st.btw.pendingAt)
	}
	sideAnswered(t, m, tt, "a-lead", 2)
	if st.btw.pending != "" {
		t.Errorf("the echo stayed: %q", st.btw.pending)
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
type failSide struct{ *client.Mock }

func (failSide) AskSide(ctx context.Context, id string, in client.PromptInput) (string, error) {
	return "", errors.New("the agent could not start")
}

// A refused question leaves no echo: it goes back to the input.
func TestBtwRefusedQuestion(t *testing.T) {
	a, _ := newAppOn(t, func(m *client.Mock) client.Source { return failSide{m} }, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	typeDraft(t, tt, "/btw why?")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	st := pageStateOf(a).states["a-lead"]
	if st.btw.pending != "" || st.btw.draft != "why?" || st.btw.err == "" || tt.HasText("Answering…") {
		t.Fatalf("pending %q draft %q err %q: %q", st.btw.pending, st.btw.draft, st.btw.err, tt.Texts())
	}
}
