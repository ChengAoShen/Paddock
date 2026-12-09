package session

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A finished turn folds to the message, "Worked for …" and its answer;
// the line opens it; the last turn stays as it is; the setting keeps
// them all open.
func TestFinishedTurnsFold(t *testing.T) {
	now := time.Now()
	turns := func(m *client.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			d.Items = []client.Item{
				{ID: "u1", Kind: "user", Time: now.Add(-10 * time.Minute), Text: "first ask"},
				{ID: "t1", Kind: "tool", Time: now.Add(-9 * time.Minute), Tool: &client.ToolCall{Kind: "read", Status: "completed", Title: "Read early.go"}},
				{ID: "a1", Kind: "agent", Time: now.Add(-6 * time.Minute), Text: "first answer"},
				{ID: "u2", Kind: "user", Time: now.Add(-2 * time.Minute), Text: "second ask"},
				{ID: "t2", Kind: "tool", Time: now.Add(-time.Minute), Tool: &client.ToolCall{Kind: "read", Status: "completed", Title: "Read late.go"}},
				{ID: "a2", Kind: "agent", Time: now, Text: "second answer"},
			}
		}}
	}
	a, _ := newAppOn(t, turns, "/session/a-backend", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"first ask", "Worked for 4 min", "first answer", "second ask", "Read late.go", "second answer"} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Read early.go") {
		t.Error("a finished turn's work shows")
	}
	if err := tt.Click("Worked for 4 min"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Read early.go") {
		t.Error("the turn did not open")
	}
	a.SaveSettings(func(s *nui.Settings) { s.KeepTurnsOpen = true })
	states["a-backend"].open = map[string]bool{}
	tt.Frame()
	if !tt.HasText("Read early.go") || tt.HasText("Worked for") {
		t.Errorf("the setting off still folds: %q", tt.Texts())
	}
}
