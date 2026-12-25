package session

import (
	"strings"
	"testing"

	"paddock/app/client"
)

// A folded turn keeps what the agent wrote at length on the way (a report
// before it waited for more), not only its last line; short lines on the
// way fold.
func TestFoldKeepsTheReport(t *testing.T) {
	report := "Findings:\n- GBK files fail to open\n- the sidebar is off by 2px\n- code CSS ignores the font\n" + strings.Repeat("detail ", 10)
	items := []client.Item{
		{ID: "u", Kind: "user", Text: "look into it"},
		{ID: "a1", Kind: "agent", Text: "Let me look at the tests."},
		{ID: "t1", Kind: "tool", Tool: &client.ToolCall{Status: "completed"}},
		{ID: "a2", Kind: "agent", Text: report},
		{ID: "t2", Kind: "tool", Tool: &client.ToolCall{Status: "completed"}},
		{ID: "a3", Kind: "agent", Text: "The rest when it is back."},
	}
	keep := make([]bool, len(items))
	kept(items, &turn{head: 0, end: len(items), keep: keep}, nil)
	if keep[1] || keep[2] || keep[4] {
		t.Errorf("kept a step or a line on the way: %v", keep)
	}
	if !keep[3] || !keep[5] {
		t.Errorf("the report or the last reply folded: %v", keep)
	}
}
