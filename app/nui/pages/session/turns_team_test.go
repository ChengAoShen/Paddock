package session

import (
	"testing"
	"time"

	"paddock/app/client"
)

// A reply that ended a turn stays visible when a team message follows
// and the agent works again: the message starts its own group.
func TestTeamMessageStartsItsOwnTurn(t *testing.T) {
	now := time.Now()
	tool := func(id string, min int) client.Item {
		return client.Item{ID: id, Kind: "tool", Time: now.Add(time.Duration(min) * time.Minute), Tool: &client.ToolCall{Kind: "read", Status: "completed", Title: id}}
	}
	for name, team := range map[string]client.Item{
		"steered user note": {ID: "m", Kind: "user", Steered: true, Time: now.Add(3 * time.Minute), Text: "[Paddock team bus] hi"},
		"origin notice":     {ID: "m", Kind: "notice", Time: now.Add(3 * time.Minute), Note: &client.Note{Kind: "prompt_team"}},
	} {
		items := []client.Item{
			{ID: "u", Kind: "user", Time: now, Text: "ask"},
			tool("t1", 1),
			{ID: "a1", Kind: "agent", Time: now.Add(2 * time.Minute), Text: "first reply"},
			team,
			tool("t2", 4),
			{ID: "a2", Kind: "agent", Time: now.Add(5 * time.Minute), Text: "second reply"},
		}
		if name == "steered user note" {
			// Steered, but a turn had ended: the fold clears it (client).
			items[3].Steered = false
		}
		heads, hidden := turnsOf(items, func(string) bool { return false }, nil, false)
		if hidden.has(2) || hidden.has(5) {
			t.Errorf("%s: a turn-ending reply is folded away", name)
		}
		if !hidden.has(1) || !hidden.has(4) {
			t.Errorf("%s: the tools do not fold", name)
		}
		if heads[0] == nil || heads[3] == nil {
			t.Errorf("%s: want a group each for the ask and the message: %v", name, heads)
		}
	}
}
