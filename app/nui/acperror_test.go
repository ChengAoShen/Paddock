package nui

import "testing"

// An agent's protocol error shows in plain words, in either language,
// with what it said kept for the tooltip; any other text is left as it is.
func TestPlainError(t *testing.T) {
	SetLang("en")
	raw := "acp error -32002: Resource not found (session 0199)"
	if p, r := PlainError(raw); p != "The agent could not find it (it may have been removed)." || r != raw {
		t.Errorf("%q %q", p, r)
	}
	ctx := "could not reload the agent's session, starting a new one: acp error -32603: Internal error"
	if p, r := PlainError(ctx); p != "could not reload the agent's session, starting a new one: The agent ran into an error of its own." || r != ctx {
		t.Errorf("%q %q", p, r)
	}
	if p, r := PlainError("acp error -31999: odd"); p != "acp error -31999: odd" || r != "" {
		t.Errorf("unknown code: %q %q", p, r)
	}
	if p, r := PlainError("effort not set"); p != "effort not set" || r != "" {
		t.Errorf("plain text: %q %q", p, r)
	}
	SetLang("zh")
	defer SetLang("en")
	if p, _ := PlainError(raw); p != "Agent 找不到它（可能已被删除）。" {
		t.Errorf("zh %q", p)
	}
}
