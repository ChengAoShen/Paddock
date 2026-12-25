package client

import "testing"

func TestModelAccounts(t *testing.T) {
	w := &Workspace{Accounts: []Account{
		{Provider: "claude", Offers: []string{"claude-opus-5-6", "claude-mythos-5-2"}},
		{Provider: "claude", Offers: []string{"claude-opus-5-6"}}, {Provider: "codex"}}}
	for ref, want := range map[string][2]int{"claude/claude-mythos-5-2": {1, 2}, "claude/claude-opus-5-6[1m]": {2, 2}, "codex/gpt": {0, 0}, "opus": {0, 0}} {
		if n, of := ModelAccounts(w, ref); n != want[0] || of != want[1] {
			t.Errorf("%s: %d of %d, want %v", ref, n, of, want)
		}
	}
}
