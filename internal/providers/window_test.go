package providers

import "testing"

func TestClaudeWindow(t *testing.T) {
	for model, want := range map[string]int{
		"claude-opus-5-5":       1000000, // natively 1M
		"claude-sonnet-5":       1000000,
		"claude-opus-4-6":       200000,
		"claude-opus-4-6[1m]":   1000000,
		"claude-haiku-4-5":      200000,
		"claude-opus-4-1":       200000,
		"claude-3-7-sonnet-old": 200000,
	} {
		if got := ClaudeWindow(model); got != want {
			t.Errorf("%s: %d, want %d", model, got, want)
		}
	}
}
