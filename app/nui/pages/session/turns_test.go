package session

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A finished turn's answer is followed by the files it changed, with the
// lines added and removed; the running turn has none yet.
func TestTurnFiles(t *testing.T) {
	edit := func(path, diff string) client.Item {
		return client.Item{Kind: "tool", Tool: &client.ToolCall{Kind: "edit", Status: "completed", Locations: []string{path}, Diff: diff}}
	}
	items := []client.Item{
		{Kind: "user", Text: "a"},
		edit("x.go", "--- a/x.go\n+++ b/x.go\n@@\n+one\n+two\n-old\n"),
		edit("x.go", "+three\n"),
		edit("y.go", "-gone\n"),
		{Kind: "agent", Text: "done"},
		{Kind: "user", Text: "b"},
		edit("z.go", "+z\n"),
		{Kind: "agent", Text: "so far"},
	}
	got := turnFiles(items, true)
	want := []fileSum{{"x.go", 3, 1}, {"y.go", 0, 1}}
	if len(got) != 1 || len(got[4]) != 2 || got[4][0] != want[0] || got[4][1] != want[1] {
		t.Fatalf("turnFiles = %+v", got)
	}
	if got := turnFiles(items, false); len(got[7]) != 1 {
		t.Errorf("the last turn, finished: %+v", got)
	}
}

// A finished turn folds to the message, "Worked for …" and its answer;
// the line opens it; the last turn stays as it is. Folding is chosen in
// the page's ⋯: without it every turn shows all its work.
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
	if tt.HasText("Worked for 4 min") || !tt.HasText("Read early.go") {
		t.Fatalf("turns fold without being asked: %q", tt.Texts())
	}
	a.SaveSettings(func(s *nui.Settings) { s.FoldTurns = true })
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
	a.SaveSettings(func(s *nui.Settings) { s.FoldTurns = false })
	states["a-backend"].open = map[string]bool{}
	tt.Frame()
	if !tt.HasText("Read early.go") || tt.HasText("Worked for") {
		t.Errorf("the setting off still folds: %q", tt.Texts())
	}
}
