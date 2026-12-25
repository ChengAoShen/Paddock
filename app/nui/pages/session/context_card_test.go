package session

import (
	"strings"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

func TestContextCardToggle(t *testing.T) {
	empty := false
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Agent.TokensIn, d.Agent.TokensCached, d.Agent.TokensCacheWrite, d.Agent.TokensOut, d.Agent.ContextUsed, d.Agent.ContextSize = 100, 74, 0, 25, 62, 100
			d.Items = []client.Item{{ID: "u", Kind: "user", Text: "Check the logs"}, {ID: "t", Kind: "tool", Tool: &client.ToolCall{Output: strings.Repeat("Routine log entry. ", 20)}}}
			if empty {
				d.Agent.TokensIn, d.Items = 0, nil
			}
		}}
	}, "/session/a-lead", false)
	tt := win(t, a, 1600, 900)
	openChanges(a, t, tt)
	summary := "Context 62% · Cache hit 74%"
	if !tt.HasText(summary) || tt.HasText("Fresh input") {
		t.Fatalf("unexpected collapsed card: %q", tt.Texts())
	}
	nuitest.Click(t, tt, "Context & cache")
	nuitest.Want(t, tt, "Context window", "74%", "Fresh input", "26", "Tools", "Replies", "Prompts", "Thinking", "Compacting can free room.")
	nuitest.Click(t, tt, "Context & cache")
	if !tt.HasText(summary) || tt.HasText("Fresh input") {
		t.Fatalf("card did not collapse: %q", tt.Texts())
	}
	empty = true
	a.Reload("session:a-lead")
	nuitest.Settle(tt)
	nuitest.Gone(t, tt, summary, "Context & cache")
}
