package nui

import "testing"

// The model search matches word by word, the separators of model ids
// aside: what the menu shows ("Sonnet 4.6") finds the pool's refs and a
// program's own rows alike (TODO-整修 (git history): the search found only
// Antigravity's own Sonnet).
func TestSeatMatch(t *testing.T) {
	for _, c := range []struct {
		q, text string
		want    bool
	}{
		{"", "anything", true},
		{"sonnet", "claude/claude-sonnet-4-6", true},
		{"sonnet 4.6", "claude/claude-sonnet-4-6", true},
		{"Sonnet 4.6", "antigravity/claude-sonnet-4-6", true},
		{"claude sonnet 4.6", "Claude Sonnet 4.6 (Thinking)", true},
		{"gpt 6.2", "codex/gpt-6.2-sol", true},
		{"gpt-6.2", "gpt-6.2-sol", true},
		{"sonnet 4.6", "claude/claude-opus-4-6", false},
		{"opus", "claude/claude-sonnet-4-6", false},
		{"池", "团队池 · claude-sonnet-4-6", true},
		{"团队 sonnet", "我的团队 claude-sonnet-4-6", true},
		{"onnet", "claude/claude-sonnet-4-6", false},
	} {
		if got := seatMatch(c.q, c.text); got != c.want {
			t.Errorf("seatMatch(%q, %q) = %v", c.q, c.text, got)
		}
	}
}
