package home

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
	"paddock/app/nui/nuitest"
)

// The default computer layout (0.0.23, draft A): the Secretary down the
// left (cols 1–2, five rows), the reports at the top right (cols 3–6, two
// rows), Needs you and Quota under them; Organization, Request routes,
// Running and Plan one row of tiles at the bottom. A stored layout is
// left alone; only nothing stored, and Reset, give the default.
func TestDefaultDeskLayout(t *testing.T) {
	want := []grid.Placement{
		at("bot", 0, 0, 2, 5),
		at("reports", 2, 0, 4, 2),
		at("needs", 2, 2, 2, 2), at("quota", 4, 2, 2, 2),
		at("org", 2, 4, 1, 1), at("routes", 3, 4, 1, 1), at("running", 4, 4, 1, 1), at("plan", 5, 4, 1, 1),
	}
	if got := defaultDesk(); !slices.Equal(got, want) {
		t.Fatalf("default: %+v", got)
	}
	noOverlap(t, defaultDesk(), deskCols)
	saved := []grid.Placement{at("quota", 0, 0, 1, 1)}
	s := nui.Settings{}
	withLayout(&s, false, saved)
	if l := layoutOf(s, false); !slices.Equal(l, grid.Fit(slices.Clone(saved), deskCols)) {
		t.Fatalf("saved layout changed: %+v", l)
	}
	resetLayout(&s, false)
	if l := layoutOf(s, false); !slices.Equal(l, grid.Fit(defaultDesk(), deskCols)) {
		t.Fatalf("reset: %+v", l)
	}
	// The phone's default is draft D (0.0.23): needs-you and quotas,
	// running, plan; no Secretary, no reports.
	if got := defaultPhone(); got[0].Kind != "needs" || len(got) != 4 || grid.Rows(got) != 6 {
		t.Fatalf("phone default changed: %+v", got)
	}
}

func botOnHome(t *testing.T) (*nui.App, *sample.Mock, *ui.Tester) {
	t.Helper()
	m := sample.New(false)
	m.SetSecretary(true)
	a, _ := nuitest.App(t, m, "en", "/home")
	tt := nuitest.Window(t, a.View, 1440, 1300)
	if w := a.Workspace(); w.Secretary == nil || !w.Secretary.Enabled || w.Secretary.Session == "" {
		t.Fatalf("no Secretary session: %+v", w.Secretary)
	}
	return a, m, tt
}

// say types text in the line to the Bot and presses Enter.
func say(t *testing.T, a *nui.App, tt *ui.Tester, text string) {
	t.Helper()
	if !tt.Focused("Say something, or assign a task…") {
		nuitest.Click(t, tt, "Say something, or assign a task…")
	}
	tt.Type(text)
	tt.Key(0, ui.KeyEnter)
}

// shown is how often text is one of the window's texts.
func shown(tt *ui.Tester, text string) int {
	n := 0
	for _, x := range tt.Texts() {
		if x == text {
			n++
		}
	}
	return n
}

func userItems(t *testing.T, m *sample.Mock, session string) []client.Item {
	t.Helper()
	d, err := m.Session(t.Context(), session)
	if err != nil {
		t.Fatal(err)
	}
	var out []client.Item
	for _, it := range d.Items {
		if it.Kind == "user" {
			out = append(out, it)
		}
	}
	return out
}

// Sending from the Secretary widget stays on the Overview: the message
// reaches its conversation, the line empties, and what it says shows in
// the widget.
func TestBotWidgetSendStaysOnHome(t *testing.T) {
	a, m, tt := botOnHome(t)
	session := a.Workspace().Secretary.Session
	before := len(userItems(t, m, session))
	say(t, a, tt, "what is blocked today")
	nuitest.Settle(tt)
	if p := a.Router.Path(); p != "/home" {
		t.Fatalf("went to %q, want to stay on /home", p)
	}
	us := userItems(t, m, session)
	if len(us) != before+1 || us[len(us)-1].Text != "what is blocked today" {
		t.Fatalf("user messages %d → %d: %+v", before, len(us), us)
	}
	if got := homeState(a).comp.Text.Peek(); got != "" {
		t.Fatalf("the line kept %q", got)
	}
	nuitest.Want(t, tt, "what is blocked today")
}

// Messages sent while the Bot works show at once, all of them, as queued;
// each shows once.
func TestBotWidgetShowsQueued(t *testing.T) {
	a, m, tt := botOnHome(t)
	session := a.Workspace().Secretary.Session
	if err := m.Prompt(t.Context(), session, client.PromptInput{Text: "a first question"}); err != nil {
		t.Fatal(err)
	}
	a.Reload("session:" + session)
	nuitest.Settle(tt)
	for _, s := range []string{"the second thing", "the third thing"} {
		say(t, a, tt, s)
	}
	nuitest.Settle(tt)
	for _, s := range []string{"the second thing", "the third thing"} {
		if n := shown(tt, s); n != 1 {
			t.Errorf("%q shown %d times: %q", s, n, tt.Texts())
		}
	}
	nuitest.Want(t, tt, "Queued")
	if left := homeState(a).sent.Peek(); len(left) != 0 {
		t.Errorf("still on their way: %+v", left)
	}
}

func events(t *testing.T, m *sample.Mock) int {
	t.Helper()
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return len(w.Events)
}

// slowHub takes a message only when the test lets it, and refuses it when
// told to.
type slowHub struct {
	*sample.Mock
	let  chan error
	mu   sync.Mutex
	took []string
}

func (h *slowHub) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	if err := <-h.let; err != nil {
		return err
	}
	h.mu.Lock()
	h.took = append(h.took, in.Text)
	h.mu.Unlock()
	return h.Mock.Prompt(ctx, id, in)
}

func (h *slowHub) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.took)
}

// Several messages sent in a row show at once, each as on its way, before
// the Hub has any; they reach it in the order they were sent, and what the
// Hub refuses goes back to the line with what waited after it.
func TestBotWidgetSendsInOrder(t *testing.T) {
	h := &slowHub{Mock: sample.New(false), let: make(chan error)}
	h.SetSecretary(true)
	nuitest.SetLang(t, "en")
	b := nui.NewSourceBackend(h, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home"})
	t.Cleanup(func() { a.Close(); b.Close() })
	// The App loads and sends in the background, as in a real window: what
	// comes back is applied by the tester's next frame.
	var post func(func())
	tt := ui.NewTester(func() { post = ui.Current().Post; a.View() }, 1440, 1300)
	defer tt.Close()
	tt.Frame()
	a.Attach(post)
	wait := func(what string, done func() bool) {
		t.Helper()
		for range 500 {
			tt.Frame()
			if done() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("%s: %q", what, tt.Texts())
	}
	st := homeState(a)
	wait("no line", func() bool { return tt.HasText("Say something, or assign a task…") })
	all := []string{"one of them", "two of them", "three of them"}
	for _, s := range all {
		say(t, a, tt, s)
	}
	for _, s := range all {
		if shown(tt, s) != 1 {
			t.Errorf("%q does not show at once: %q", s, tt.Texts())
		}
	}
	if n := shown(tt, "Sending…"); n != 3 {
		t.Errorf("%d say they are on their way, want 3", n)
	}
	if len(h.got()) != 0 {
		t.Fatalf("the Hub has %q", h.got())
	}
	// The next leaves once a frame has applied the answer to the last, so
	// the frames go on while the Hub waits to answer.
	answer := func(err error) {
		t.Helper()
		wait("nothing was on its way to the Hub", func() bool {
			select {
			case h.let <- err:
				return true
			default:
				return false
			}
		})
	}
	answer(nil)
	answer(nil)
	wait("two not told", func() bool { return len(h.got()) == 2 && !st.sent.Peek()[len(st.sent.Peek())-1].told })
	if got := h.got(); !slices.Equal(got, all[:2]) {
		t.Fatalf("the Hub got %q", got)
	}
	say(t, a, tt, "four of them")
	answer(errors.New("the Hub is away"))
	wait("not back in the line", func() bool { return st.comp.Text.Peek() == "three of them\nfour of them" })
	for _, s := range st.sent.Peek() {
		if !s.told {
			t.Errorf("%q still waits to be sent", s.in.Text)
		}
	}
}

// An image attached to the line goes with the message.
func TestBotWidgetAttachedImageSent(t *testing.T) {
	a, m, tt := botOnHome(t)
	session := a.Workspace().Secretary.Session
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	ats := homeState(a).comp.Ats
	ats.Add(nui.NewAttachment("pasted.png", buf.Bytes()))
	if l := ats.List.Peek(); len(l) != 1 || !l[0].Image() {
		t.Fatalf("not attached as an image: %+v", l)
	}
	nuitest.Settle(tt)
	say(t, a, tt, "look at this")
	nuitest.Settle(tt)
	if p := a.Router.Path(); p != "/home" {
		t.Fatalf("went to %q", p)
	}
	us := userItems(t, m, session)
	if len(us) == 0 || !strings.Contains(us[len(us)-1].Text, "look at this") || len(us[len(us)-1].Images) != 1 {
		t.Fatalf("the image did not go with the message: %+v", us)
	}
	if l := ats.List.Peek(); len(l) != 0 {
		t.Fatalf("the attachment stayed: %+v", l)
	}
}

// The line to the Bot shows only while it is on; off, the widget says
// what turning it on means.
func TestBotWidgetComposerOnlyWhenOn(t *testing.T) {
	for _, on := range []bool{false, true} {
		m := sample.New(false)
		m.SetSecretary(on)
		a, _ := nuitest.App(t, m, "en", "/home")
		tt := nuitest.Window(t, a.View, 1440, 1300)
		has := tt.HasText("Say something, or assign a task…")
		says := tt.HasText("It watches every team once it is on; it uses quota only then.")
		if has != on || says == on {
			t.Errorf("Secretary on=%v: line shown %v, explanation shown %v", on, has, says)
		}
	}
}

// What reads as an event of the plan goes to the Bot as any message: it
// proposes the plan itself, and nothing is made before its card is confirmed
// (B14).
func TestBotLinePlansGoToTheBot(t *testing.T) {
	a, m, tt := botOnHome(t)
	session := a.Workspace().Secretary.Session
	before := events(t, m)
	say(t, a, tt, "明天 14:30 交幻灯片")
	nuitest.Settle(tt)
	us := userItems(t, m, session)
	if len(us) == 0 || us[len(us)-1].Text != "明天 14:30 交幻灯片" {
		t.Fatalf("the Bot did not get it: %+v", us)
	}
	if got := events(t, m); got != before || homeState(a).comp.Text.Peek() != "" {
		t.Errorf("events %d, then %d; the line has %q", before, got, homeState(a).comp.Text.Peek())
	}
}
