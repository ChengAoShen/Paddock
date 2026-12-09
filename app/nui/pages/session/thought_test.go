package session

import "testing"

// A thought under a second says no time: Codex's summaries come at once
// and showed "Thinking · 0s".
func TestThoughtHead(t *testing.T) {
	if got := thoughtHead(0.2); got != "Thinking" {
		t.Errorf("0.2 s: %q", got)
	}
	if got := thoughtHead(9); got != "Thinking · 9s" {
		t.Errorf("9 s: %q", got)
	}
}
