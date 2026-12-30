package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// nativeCodexSample runs the sample's Codex sessions through Paddock's own
// driver (the goal's Pause and Clear then go at once).
type nativeCodexSample struct{ *sample.Mock }

func (n nativeCodexSample) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := n.Mock.Session(ctx, id)
	if d != nil && d.Agent.Program == "codex" {
		d.Agent.Driver = "native"
	}
	return d, err
}

// sent reports whether text went to the session: a message of the
// conversation, or one waiting in its queue.
func sent(t *testing.T, m *sample.Mock, id, text string) bool {
	t.Helper()
	d := detail(t, m, id)
	for _, it := range d.Items {
		if it.Kind == "user" && it.Text == text {
			return true
		}
	}
	for _, q := range d.Queue {
		if q.Text == text {
			return true
		}
	}
	return false
}

// The header's Background chip counts what runs in the background and
// opens the list: a line for each task, its state and Stop while it runs; a
// click shows its command and last lines. Stopping one ends it with a quiet line.
func TestBackgroundChipAndPanel(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Background task finished: Run the auth tests") {
		t.Errorf("no line for the task that ended in %q", tt.Texts())
	}
	if tt.HasText("Start the web dev server") {
		t.Fatal("the panel is open before a click")
	}
	if err := tt.Click("Background · 1"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	for _, s := range []string{"Background tasks", "Start the web dev server", "Run the auth tests", "Done"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the panel: %q", s, tt.Texts())
		}
	}
	if tt.HasText("$ npm run dev") {
		t.Error("a task shows its command before a click")
	}
	nuitest.Click(t, tt, "Start the web dev server")
	out := false
	for _, s := range tt.Texts() {
		out = out || strings.Contains(s, "http://localhost:5173/")
	}
	if !out {
		t.Error("the dev server's last lines are not shown")
	}
	if err := tt.Click("Stop Start the web dev server"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	d := detail(t, m, "a-lead")
	if d.Tasks[0].Status != client.TaskStopped {
		t.Fatalf("the dev server was not stopped: %+v", d.Tasks[0])
	}
	tt.Frame()
	if !tt.HasText("Background task stopped: Start the web dev server") {
		t.Errorf("no line for the stopped task: %q", tt.Texts())
	}
	if tt.HasText("Stop Start the web dev server") {
		t.Errorf("after the stop: %q", tt.Texts())
	}
	// None runs: closed, the panel's chip goes.
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	if tt.HasText("Background tasks") || tt.HasText("Background · 0") {
		t.Errorf("a chip with nothing running: %q", tt.Texts())
	}
}

// The panel stays open after other pages were shown: the page left stays
// made, and its own panel, whose button is out of sight, closed this one's
// as it opened (they shared a switch).
func TestBackgroundPanelStaysAfterOtherPages(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	frames(tt, 2)
	for _, p := range []string{"/board", "/session/a-lead", "/reports", "/session/a-lead"} {
		a.Go(p)
		for range 40 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	nuitest.Click(t, tt, "Background · 1")
	for range 20 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	nuitest.Want(t, tt, "Background tasks", "Start the web dev server")
}

// The same for everything the composer and the header open: each opens, and
// stays, after its page was left and shown again.
func TestPanelsStayAfterOtherPages(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := window(t, a.View, 1440, 900)
	run := func(n int) {
		for range n {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	run(2)
	for _, p := range []string{"/board", "/session/a-lead", "/reports", "/session/a-lead"} {
		a.Go(p)
		run(40)
	}
	for _, starts := range []string{"Program", "Claude Code · ", "Ask before", "Effort: ", "Agent options", "Side question", "More"} {
		before := len(tt.Texts())
		var hit string
		for _, x := range tt.AccessAll() {
			if strings.HasPrefix(x.Name, starts) && x.Bounds.X > 240 && x.Bounds.W > 0 {
				hit = x.Name
				tt.ClickAt(ui.Point{X: x.Bounds.X + x.Bounds.W/2, Y: x.Bounds.Y + x.Bounds.H/2})
				break
			}
		}
		if hit == "" {
			t.Errorf("no button %q", starts)
			continue
		}
		run(30)
		if n := len(tt.Texts()); n <= before {
			t.Errorf("%q opened nothing that stays (%d texts, %d before)", hit, n, before)
		}
		tt.Key(0, ui.KeyEscape)
		run(30)
	}
}

// A session without background tasks has no chip.
func TestNoBackgroundChip(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Background · ") {
			t.Fatalf("a chip without tasks: %q", s)
		}
	}
}

// On a phone the ⋯ opens the tasks, on a sheet.
func TestBackgroundSheetOnPhone(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", true)
	tt := window(t, a.PhoneView("/session/a-lead"), 402, 874)
	tt.Frame()
	for _, s := range []string{"More", "Background · 1"} {
		if err := tt.Click(s); err != nil {
			t.Fatalf("%v in %q", err, tt.Texts())
		}
		frames(tt, 3)
	}
	tt.Frame()
	if !tt.HasText("Background tasks") || !tt.HasText("Start the web dev server") || !tt.HasText("Stop Start the web dev server") {
		t.Errorf("no sheet: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Start the web dev server") {
		t.Error("the sheet did not close")
	}
}

// A review is a card: what was reviewed, the verdict, each finding with
// its priority and place; a finding opens its file's diff in Changes.
func TestReviewCard(t *testing.T) {
	a, _ := newApp(t, "/session/a-flaky", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Review of current changes", "2 findings", "Two issues in the polling fix.", "P1", "Stop the ticker when the poller exits",
		"internal/pool/poll.go:42–48", "internal/pool/poll_test.go:17"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Stop the ticker when the poller exits"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	st := stateOf(a, "a-flaky")
	if st.chg.file.Peek() != "internal/pool/poll.go" || !sideShows(a) {
		t.Errorf("the finding did not open its diff: file %q, panel %v", st.chg.file.Peek(), sideShows(a))
	}
	if !tt.HasText("Changed files") {
		t.Errorf("the Changes panel is not open: %q", tt.Texts())
	}
}

// "Set a goal…" asks for the objective and sets it; the goal's line of
// the work strip over the composer shows it with its state and who runs
// it, and Resume, Pause and Stop go at once (SessionAPI.ControlGoal).
func TestGoalBar(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if tt.HasText("Goal") {
		t.Fatal("a goal bar without a goal")
	}
	_ = tt.Click("More")
	tt.Frame()
	if err := clickAll(tt, "More", "Set a goal…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Type("Ship passkeys")
	tt.Frame()
	if err := tt.Click("Set goal"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	for range 3 {
		tt.Frame()
	}
	if g := detail(t, m, "a-backend").Goal; g == nil || g.Objective != "Ship passkeys" || g.Status != client.GoalRunning {
		t.Fatalf("the goal was not set: %+v", g)
	}
	tt.Frame()
	for _, s := range []string{"Goal: Ship passkeys"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}

	a, m = newAppOn(t, func(m *sample.Mock) client.Source { return nativeCodexSample{m} }, "/session/a-flaky", false)
	tt = window(t, a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"Goal", "The quota polling test passes 200 runs in a row", "Paused"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Resume the goal"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	deadline := time.Now().Add(5 * time.Second)
	for detail(t, m, "a-flaky").Goal.Status != client.GoalRunning {
		if time.Now().After(deadline) {
			t.Fatal("the goal was not resumed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	tt.Frame()
	if err := tt.Click("Pause the goal"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	if g := detail(t, m, "a-flaky").Goal; g.Status != client.GoalPaused {
		t.Errorf("Pause did not go at once: %+v", g)
	}
	if err := tt.Click("Stop the goal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if g := detail(t, m, "a-flaky").Goal; g == nil || g.Status != client.GoalStopped {
		t.Fatalf("not stopped: %+v", g)
	}
	if err := tt.Click("Remove the goal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if g := detail(t, m, "a-flaky").Goal; g != nil {
		t.Errorf("not cleared: %+v", g)
	}
	tt.Frame()
	if tt.HasText("The quota polling test passes 200 runs in a row") {
		t.Error("the goal bar stayed")
	}
}
