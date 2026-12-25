package session

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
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
	sums := func(busy bool) map[int][]fileSum {
		out := map[int][]fileSum{}
		for at, sp := range turnFiles(items, busy) {
			out[at] = fileSums(items[sp.from:sp.to])
		}
		return out
	}
	got := sums(true)
	want := []fileSum{{"x.go", 3, 1}, {"y.go", 0, 1}}
	if len(got) != 1 || len(got[4]) != 2 || got[4][0] != want[0] || got[4][1] != want[1] {
		t.Fatalf("turnFiles = %+v", got)
	}
	if got := sums(false); len(got[7]) != 1 {
		t.Errorf("the last turn, finished: %+v", got)
	}
}

// A finished turn folds to the message, "Worked for … · N steps" and its
// answer, the last one too once it is over; the line opens it. Folding is
// on unless turned off in the page's ⋯: then every turn shows its work.
func TestFinishedTurnsFold(t *testing.T) {
	now := time.Now()
	turns := func(m *sample.Mock) client.Source {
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
	a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = false }) // as by default
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	for _, s := range []string{"first ask", "Worked for 4 min · 1 step", "first answer", "second ask", "second answer"} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
	if tt.HasText("Read early.go") || tt.HasText("Read late.go") {
		t.Error("a finished turn's work shows (the last one's too)")
	}
	if err := tt.Click("Worked for 4 min · 1 step"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Read early.go") {
		t.Error("the turn did not open")
	}
	a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = true })
	stateOf(a, "a-backend").open.Clear()
	tt.Frame()
	if !tt.HasText("Read early.go") || tt.HasText("Worked for") {
		t.Errorf("the setting off still folds: %q", tt.Texts())
	}
}

// What the person sent while the agent worked stays in view once the turn
// is over and folded, also when it was stopped without a reply.
func TestFoldedTurnKeepsSteeredMessages(t *testing.T) {
	step := func(id string) client.Item {
		return client.Item{ID: id, Kind: "tool", Tool: &client.ToolCall{Kind: "execute", Status: "completed"}}
	}
	items := []client.Item{{ID: "u1", Kind: "user"}, step("t1"), {ID: "s1", Kind: "user", Steered: true}, step("t2"),
		{ID: "s2", Kind: "user", Steered: true}, {ID: "u2", Kind: "user"}}
	_, hidden := turnsOf(items, func(string) bool { return false }, nil, true)
	for i, want := range []bool{false, true, false, true, false, false} {
		if hidden.has(i) != want {
			t.Errorf("%s hidden %v, want %v", items[i].ID, hidden.has(i), want)
		}
	}
}
