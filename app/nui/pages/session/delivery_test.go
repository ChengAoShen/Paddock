package session

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// typeDraft puts s in the composer.
func typeDraft(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type(s)
	tt.Frame()
}

// working opens the session and sends a first message, so that the
// mock's agent has a turn running.
func working(t *testing.T, id string, phone bool) (*nui.App, *sample.Mock, *ui.Tester) {
	t.Helper()
	a, m := newApp(t, "/session/"+id, phone)
	m.SetTurnTime(time.Minute) // the turn runs for as long as the test acts on it
	tt := window(t, a.View, 1440, 900)
	if phone {
		tt = window(t, a.PhoneView("/session/"+id), 402, 874)
	}
	tt.Frame()
	if err := m.Prompt(t.Context(), id, client.PromptInput{Text: "first thing"}); err != nil {
		t.Fatal(err)
	}
	a.Reload("session:" + id)
	tt.Frame()
	return a, m, tt
}

func lastUser(d *client.SessionDetail) client.Item {
	for i := len(d.Items) - 1; i >= 0; i-- {
		if d.Items[i].Kind == "user" {
			return d.Items[i]
		}
	}
	return client.Item{}
}

func queued(d *client.SessionDetail) string {
	var out []string
	for _, q := range d.Queue {
		out = append(out, q.Text)
	}
	return strings.Join(out, ",")
}

// While the agent works the send button says what Enter does, and its
// menu has the other ways: Steer now only for an agent that takes it.
func TestWorkingSendMenu(t *testing.T) {
	a, m, tt := working(t, "a-backend", false) // Codex: steers
	typeDraft(t, tt, "look at the tests too")
	if _, ok := tt.Find("Queue"); !ok {
		t.Fatalf("the send button does not say Queue: %q", tt.Texts())
	}
	if _, ok := tt.Find("Send"); ok {
		t.Error("a plain Send while the agent works")
	}
	if err := tt.Click("More ways to send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := strings.Join(menuTexts(tt), "|"); got != "Queue|Steer now|Stop and send" && got != "Drag down to close|Queue|Steer now|Stop and send" {
		t.Fatalf("menu %q", got)
	}
	if err := tt.Click("Steer now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d := detail(t, m, "a-backend")
	if u := lastUser(d); u.Text != "look at the tests too" || !u.Steered || len(d.Queue) != 0 {
		t.Fatalf("Steer now: last user %+v, queue %q", u, queued(d))
	}
	tt.Frame()
	if !tt.HasText("Sent while working") {
		t.Errorf("the steered message is not marked: %q", tt.Texts())
	}
	if st := pageStateOf(a).states["a-backend"]; st.comp.text.Peek() != "" {
		t.Errorf("draft kept: %q", st.comp.text.Peek())
	}
	// Stop and send: the turn ends and the message runs; what waits stays.
	typeDraft(t, tt, "wait your turn")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeDraft(t, tt, "do this instead")
	if err := tt.Click("More ways to send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Stop and send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d = detail(t, m, "a-backend")
	if u := lastUser(d); u.Text != "do this instead" || u.Steered || queued(d) != "wait your turn" || d.QueuePaused || !d.Busy {
		t.Fatalf("Stop and send: last user %+v, queue %q paused=%v busy=%v", u, queued(d), d.QueuePaused, d.Busy)
	}
}

// An agent that cannot be steered has no Steer, and the menu says why.
func TestWorkingSendMenuWithoutSteer(t *testing.T) {
	a, m, tt := working(t, "a-frontend", false) // Antigravity: reads between turns
	a.SaveSettings(func(s *nui.Settings) { s.WorkingEnter = client.DeliverSteer })
	typeDraft(t, tt, "one more")
	if _, ok := tt.Find("Queue"); !ok {
		t.Fatalf("the send button does not say Queue: %q", tt.Texts())
	}
	if err := tt.Click("More ways to send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	want := "Queue|Stop and send|Antigravity CLI reads messages only between turns"
	if got := strings.Join(menuTexts(tt), "|"); got != want {
		t.Fatalf("menu %q", got)
	}
	_ = tt.Click("Antigravity CLI reads messages only between turns")
	if len(menuTexts(tt)) == 0 || len(detail(t, m, "a-frontend").Queue) != 0 {
		t.Error("the hint can be chosen")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	// Enter queues, whatever the setting.
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if d := detail(t, m, "a-frontend"); queued(d) != "one more" {
		t.Fatalf("queue %q", queued(d))
	}
}

// Enter does what the setting says and ⌘/Ctrl+Enter the other.
func TestWorkingEnterSetting(t *testing.T) {
	a, m, tt := working(t, "a-backend", false)
	typeDraft(t, tt, "queued by enter")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	d := detail(t, m, "a-backend")
	if queued(d) != "queued by enter" {
		t.Fatalf("Enter by default: queue %q", queued(d))
	}
	typeDraft(t, tt, "steered by cmd enter")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	d = detail(t, m, "a-backend")
	if u := lastUser(d); u.Text != "steered by cmd enter" || !u.Steered || queued(d) != "queued by enter" {
		t.Fatalf("Cmd+Enter by default: last user %+v, queue %q", u, queued(d))
	}
	a.SaveSettings(func(s *nui.Settings) { s.WorkingEnter = client.DeliverSteer })
	typeDraft(t, tt, "steered by enter")
	if _, ok := tt.Find("Steer"); !ok {
		t.Fatalf("the send button does not say Steer: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	d = detail(t, m, "a-backend")
	if u := lastUser(d); u.Text != "steered by enter" || !u.Steered {
		t.Fatalf("Enter, set to steer: last user %+v", u)
	}
	typeDraft(t, tt, "queued by cmd enter")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if d = detail(t, m, "a-backend"); queued(d) != "queued by enter,queued by cmd enter" {
		t.Fatalf("Cmd+Enter, set to steer: queue %q", queued(d))
	}
	// The button does the default too.
	typeDraft(t, tt, "steered by the button")
	if err := tt.Click("Steer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if u := lastUser(detail(t, m, "a-backend")); u.Text != "steered by the button" || !u.Steered {
		t.Fatalf("the button: last user %+v", u)
	}
}

// A queued message can be sent now and moved; after a Stop the queue is
// paused, and Resume lets it go on.
func TestQueueSendNowReorderPause(t *testing.T) {
	_, m, tt := working(t, "a-frontend", false) // cannot steer: Send now stops the turn
	for _, s := range []string{"alpha", "beta"} {
		typeDraft(t, tt, s)
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
	}
	if d := detail(t, m, "a-frontend"); queued(d) != "alpha,beta" {
		t.Fatalf("queue %q", queued(d))
	}
	tt.Frame()
	// Only beta can move up, only alpha down.
	if err := tt.Click("Move up"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := detail(t, m, "a-frontend"); queued(d) != "beta,alpha" {
		t.Fatalf("after Move up: %q", queued(d))
	}
	tt.Frame()
	if err := tt.Click("Move down"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := detail(t, m, "a-frontend"); queued(d) != "alpha,beta" {
		t.Fatalf("after Move down: %q", queued(d))
	}
	tt.Frame()
	if tt.HasText("Queue paused") {
		t.Error("paused before any Stop")
	}
	if err := tt.Click("Stop"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d := detail(t, m, "a-frontend")
	if !d.QueuePaused || queued(d) != "alpha,beta" {
		t.Fatalf("Stop: paused=%v queue %q", d.QueuePaused, queued(d))
	}
	tt.Frame()
	if !tt.HasText("Queue paused") {
		t.Fatalf("no paused row: %q", tt.Texts())
	}
	if err := tt.Click("Resume queue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d = detail(t, m, "a-frontend")
	if u := lastUser(d); d.QueuePaused || u.Text != "alpha" || queued(d) != "beta" {
		t.Fatalf("Resume: paused=%v last user %q queue %q", d.QueuePaused, u.Text, queued(d))
	}
	tt.Frame()
	if tt.HasText("Queue paused") {
		t.Error("paused row left after Resume")
	}
	// Send now: the running turn stops for it.
	tt.Advance(time.Second) // the list has followed its end
	tt.Frame()
	if err := tt.Click("Send now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d = detail(t, m, "a-frontend")
	if u := lastUser(d); u.Text != "beta" || u.Steered || len(d.Queue) != 0 || !d.Busy {
		t.Fatalf("Send now: last user %+v queue %q busy=%v", u, queued(d), d.Busy)
	}
}

// Send now on an agent that steers hands the message to the running turn.
func TestQueueSendNowSteers(t *testing.T) {
	_, m, tt := working(t, "a-backend", false)
	typeDraft(t, tt, "and the docs")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Send now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	d := detail(t, m, "a-backend")
	if u := lastUser(d); u.Text != "and the docs" || !u.Steered || len(d.Queue) != 0 {
		t.Fatalf("Send now: last user %+v queue %q", u, queued(d))
	}
}

// On a phone the ways are first in the sheet of the composer's line, only
// while something is written; Send queues it as Enter does on a computer.
func TestWorkingSendMenuOnPhone(t *testing.T) {
	_, m, tt := working(t, "a-backend", true)
	typeDraft(t, tt, "from the phone")
	frames(tt, 3)
	line := func() ui.Rect {
		t.Helper()
		for _, n := range tt.AccessAll() {
			if strings.HasPrefix(n.Name, "Model and permissions: ") && n.Bounds.H > 0 {
				return n.Bounds
			}
		}
		t.Fatalf("no line of settings: %q", tt.Texts())
		return ui.Rect{}
	}
	if r := line(); r.H < 44 {
		t.Errorf("the line is %v high", r.H)
	}
	tt.ClickAt(line().Center())
	frames(tt, 3)
	got := strings.Join(menuTexts(tt), "|")
	for _, want := range []string{"Queue", "Steer now", "Stop and send", "Program", "Model", "Permission mode"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the sheet: %q", want, got)
		}
	}
	if err := tt.Click("Steer now"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if d := detail(t, m, "a-backend"); !lastUser(d).Steered || len(d.Queue) != 0 {
		t.Fatalf("not steered: %+v", lastUser(d))
	}
	typeDraft(t, tt, "then this")
	frames(tt, 3)
	if err := tt.Click("Queue"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if d := detail(t, m, "a-backend"); queued(d) != "then this" {
		t.Fatalf("queue %q", queued(d))
	}
	for _, s := range []string{"Send now", "Remove"} {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q on the queued message: %q", s, tt.Texts())
		}
		if r.H < 44 {
			t.Errorf("%q is %v high, under 44pt", s, r.H)
		}
	}
}
