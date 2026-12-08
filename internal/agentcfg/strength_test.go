package agentcfg

import "testing"

func TestStrongestModel(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}, "claude-opus-5-5"},
		{[]string{"gpt-6-luna", "gpt-6.2-sol", "gpt-6-sol"}, "gpt-6.2-sol"},
		{[]string{"codex/gpt-6-luna", "claude/claude-opus-4-6", "claude/claude-opus-5-5"}, "claude/claude-opus-5-5"},
		{[]string{"default", "gpt-6-luna"}, "gpt-6-luna"},
		{[]string{"gpt-6-2-astra", "gpt-6.2-sol"}, "gpt-6-2-astra"},
		{[]string{"prompt-model", "gpt-5"}, "gpt-5"},
		{nil, ""},
	} {
		if got := StrongestModel(c.in); got != c.want {
			t.Errorf("StrongestModel(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
