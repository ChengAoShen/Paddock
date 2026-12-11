package modelinfo

import "testing"

func TestStrongest(t *testing.T) {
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
		if got := Strongest(c.in); got != c.want {
			t.Errorf("Strongest(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestScarceAndBand(t *testing.T) {
	for _, m := range []string{"claude/claude-fable-5-2", "codex/gpt-6.2-astra", "anthropic/claude-mythos-1"} {
		if !IsScarce(m) {
			t.Errorf("IsScarce(%q) = false, want true", m)
		}
	}
	for _, m := range []string{"claude/claude-opus-5-5", "claude/claude-sonnet-5-5", "codex/gpt-6.2-sol", "antigravity/gemini-4-neon"} {
		if IsScarce(m) {
			t.Errorf("IsScarce(%q) = true, want false", m)
		}
	}
	for _, m := range []string{"codex/gpt-6.2-sol", "claude/claude-sonnet-5-5", "antigravity/gemini-4-neon"} {
		if b := Band(m); b != 2 {
			t.Errorf("Band(%q) = %d, want 2 (main coding band)", m, b)
		}
	}
	if Band("claude/claude-opus-5-5") != 3 || Band("claude/claude-haiku-5-5") != 0 {
		t.Errorf("unexpected bands for opus/haiku")
	}
}
