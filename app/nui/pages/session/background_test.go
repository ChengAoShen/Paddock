package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// nativeCodexSample runs the sample's Codex sessions through Paddock's own
// driver (the goal's Pause and Clear then go at once).
type nativeCodexSample struct{ *client.Mock }

func (n nativeCodexSample) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := n.Mock.Session(ctx, id)
	if d != nil && d.Agent.Program == "codex" {
		d.Agent.Driver = "native"
	}
	return d, err
}

// sent reports whether text went to the session: a message of the
// conversation, or one waiting in its queue.
func sent(t *testing.T, m *client.Mock, id, text string) bool {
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
// opens the list: each task's state, how long it ran, its command and last
// lines, Stop while it runs. Stopping one ends it with a quiet line.
func TestBackgroundChipAndPanel(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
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
	for _, s := range []string{"Background tasks", "Start the web dev server", "$ npm run dev", "Run the auth tests", "exit code 0", "Done · 3m 30s"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the panel: %q", s, tt.Texts())
		}
	}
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
	// None runs: the chip counts them all, its dot still, and has no Stop.
	if !tt.HasText("Background · 2") || tt.HasText("Stop Start the web dev server") {
		t.Errorf("after the stop: %q", tt.Texts())
	}
}

// A session without background tasks has no chip.
func TestNoBackgroundChip(t *testing.T) {
	a, _ := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Background · ") {
			t.Fatalf("a chip without tasks: %q", s)
		}
	}
}

// On a phone the chip opens the tasks as a sheet.
func TestBackgroundSheetOnPhone(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", true)
	tt := ui.NewTester(a.PhoneView("/session/a-lead"), 402, 874)
	tt.Frame()
	if err := tt.Click("Background · 1"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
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
	tt := ui.NewTester(a.View, 1440, 900)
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
	st := stateOf("a-flaky")
	if st.chg.file != "internal/pool/poll.go" || !side {
		t.Errorf("the finding did not open its diff: file %q, panel %v", st.chg.file, side)
	}
	if !tt.HasText("Changed files") {
		t.Errorf("the Changes panel is not open: %q", tt.Texts())
	}
}

// "Review changes…" in the header's ⋯ sends Codex's /review; against a
// branch (from the Changes panel too) asks which, then /review-branch.
func TestReviewMenus(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Review changes…", "Uncommitted changes"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	for range 3 {
		tt.Frame()
	}
	if !sent(t, m, "a-backend", "/review") {
		t.Fatal("/review was not sent")
	}
	// The Changes panel has it too.
	if err := tt.Click("Changes · 3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Review changes…"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Against a branch…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if !tt.HasText("Review against a branch") {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	tt.Type("-next")
	tt.Frame()
	if err := tt.Click("Review"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if !sent(t, m, "a-backend", "/review-branch main-next") {
		t.Errorf("/review-branch was not sent: %+v", detail(t, m, "a-backend").Queue)
	}
	// Not a Codex session: no review.
	a, _ = newApp(t, "/session/a-frontend", false)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	_ = tt.Click("More")
	tt.Frame()
	for _, s := range tt.Menu() {
		if strings.Contains(s, "Review changes") {
			t.Errorf("a session of another agent offers %q", s)
		}
	}
}

// "Set a goal…" asks for the objective and sets it; the goal's line of
// the work strip over the composer shows it with its state and who runs
// it, and Resume, Pause and Stop go at once (BackgroundOps.ControlGoal).
func TestGoalBar(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if tt.HasText("Goal") {
		t.Fatal("a goal bar without a goal")
	}
	_ = tt.Click("More")
	tt.Frame()
	if err := tt.ChooseMenuItem("Set a goal…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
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
	for _, s := range []string{"Goal: Ship passkeys", "Run by Codex itself"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}

	a, m = newAppOn(t, func(m *client.Mock) client.Source { return nativeCodexSample{m} }, "/session/a-flaky", false)
	tt = ui.NewTester(a.View, 1440, 900)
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
