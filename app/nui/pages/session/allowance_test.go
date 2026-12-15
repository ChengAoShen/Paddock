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

// The allowance line says when it is back, in the reader's clock.
func TestAllowanceNote(t *testing.T) {
	at := time.Now().Add(2 * time.Hour)
	n := &client.Note{Kind: "allowance", Title: client.AllowanceWaiting, Detail: at.Format(time.RFC3339)}
	if s := noteText(n); !strings.HasPrefix(s, "Out of allowance, back at ") || !strings.HasSuffix(s, at.Local().Format("15:04")) {
		t.Fatalf("waiting: %q", s)
	}
	n.Title = client.AllowanceResumed
	if s := noteText(n); s != "Allowance is back; continuing" {
		t.Fatalf("resumed: %q", s)
	}
}

// allowanceItems is a conversation that ran out of allowance for six
// minutes: the turn before ended at once, Paddock's continue began the
// work after the wait.
func allowanceItems(now time.Time, running bool) []client.Item {
	t0 := now.Add(-8 * time.Minute)
	items := []client.Item{
		{ID: "u1", Kind: "user", Time: t0, Text: "Write hello.txt"},
		{ID: "t1", Kind: "tool", Time: t0.Add(5 * time.Second), Tool: &client.ToolCall{Title: "Read notes.md", Kind: "read", Status: "completed"}},
		{ID: "a1", Kind: "agent", Time: t0.Add(10 * time.Second), Text: "You've hit your usage limit."},
		{ID: "n1", Kind: "notice", Time: t0.Add(11 * time.Second), Note: &client.Note{Kind: "allowance", Title: client.AllowanceWaiting, Detail: t0.Add(6 * time.Minute).Format(time.RFC3339)}},
		{ID: "u2", Kind: "user", Time: t0.Add(6 * time.Minute), Text: "The model's allowance is back. Continue where you left off.", Resumed: true},
		{ID: "t2", Kind: "tool", Time: t0.Add(6*time.Minute + 5*time.Second), Tool: &client.ToolCall{Title: "Write hello.txt", Kind: "edit", Status: "completed"}},
		{ID: "a2", Kind: "agent", Time: t0.Add(6*time.Minute + 20*time.Second), Text: "Done: hello.txt says hi."},
	}
	if !running {
		items = append(items, client.Item{ID: "u3", Kind: "user", Time: now.Add(-time.Minute), Text: "Thanks"},
			client.Item{ID: "a3", Kind: "agent", Time: now.Add(-50 * time.Second), Text: "You're welcome."})
	}
	return items
}

// Paddock's continue after the allowance came back is a quiet line in the
// page's words, not a message of the person's; the wait is no work: the
// turn before worked seconds, the one after counts from the continue.
func TestAllowanceContinueIsQuiet(t *testing.T) {
	now := time.Now()
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy, d.Items = false, allowanceItems(now, false)
		}}
	}, "/session/a-docs", false)
	a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = false })
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	if tt.HasText("The model's allowance is back. Continue where you left off.") {
		t.Fatalf("the continue shows as a message: %q", tt.Texts())
	}
	if !tt.HasText("Allowance is back; carrying on with the work") {
		t.Fatalf("no quiet line for the continue: %q", tt.Texts())
	}
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Worked for 6 min") {
			t.Fatalf("the wait counted as work: %q", s)
		}
	}
	if !tt.HasText("Worked for 11 s") || !tt.HasText("Worked for 20 s") {
		t.Fatalf("turn lengths: %q", tt.Texts())
	}
	// While the work after the wait runs, its clock starts at the continue.
	if got := workText("", "", allowanceItems(now, true), now); !strings.HasPrefix(got, "Working for 2 min") {
		t.Fatalf("working line %q", got)
	}
}

// Claude Code's echo of the goal Paddock set (with Paddock's note) is the
// goal's quiet line, and the verdict line is no reply text.
func TestGoalEchoAndVerdictAreQuiet(t *testing.T) {
	now := time.Now()
	note := "(Paddock: when the goal is fully met and checked, end your final reply with a line that says only GOAL DONE. If it cannot be met without the person, end it instead with a line \"GOAL BLOCKED: <why>\"; that line also ends the goal.)"
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			d.Items = []client.Item{
				{ID: "g1", Kind: "user", Goal: true, Time: now.Add(-time.Minute), Text: "/goal create done.txt\n\n" + note},
				{ID: "e1", Kind: "agent", Time: now.Add(-59 * time.Second), Text: "Goal set: create done.txt " + note},
				{ID: "r1", Kind: "agent", Time: now.Add(-30 * time.Second), Text: "Created done.txt with ok.\n\nGOAL DONE"},
			}
		}}
	}, "/session/a-docs", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	for _, s := range tt.Texts() {
		if strings.Contains(s, "(Paddock: when the goal") || strings.Contains(s, "GOAL DONE") {
			t.Fatalf("Paddock's goal machinery shows as reply text: %q", s)
		}
	}
	if !tt.HasText("Goal · create done.txt") || !tt.HasText("Created done.txt with ok.") {
		t.Fatalf("texts %q", tt.Texts())
	}
	// one goal line for the round: the echo is none of its own
	n := 0
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Goal · ") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d goal lines: %q", n, tt.Texts())
	}
}

// Codex through its adapter may say a write is denied instead of asking
// in "Ask before changes": the mode menu says so. Its built-in driver asks.
func TestCodexModeMenuSaysItMayNotAsk(t *testing.T) {
	for _, driver := range []string{"", "native"} {
		a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
			return with{m, func(d *client.SessionDetail) { d.Busy, d.Agent.Driver = false, driver }}
		}, "/session/a-docs", false)
		tt := ui.NewTester(a.View, 1440, 900)
		frames(tt, 3)
		if err := tt.Click("Ask before changes"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		tt.Frame()
		has := false
		for _, s := range tt.Menu() {
			has = has || s == "Codex sometimes says it cannot write instead of asking."
		}
		if has != (driver == "") {
			t.Errorf("driver %q: menu %q", driver, tt.Menu())
		}
		tt.CloseMenu()
	}
}
