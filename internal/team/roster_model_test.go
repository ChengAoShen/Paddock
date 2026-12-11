package team

import "testing"

// The model of a delegation the roster fills is the model of the row whose
// program it takes, not of another row with the same role.
func TestFromRosterKeepsModelWithProgram(t *testing.T) {
	roster := []MemberSpec{
		{Agent: "codex", Model: "gpt-5", Role: "worker", Name: "Backend"},
		{Agent: "claude", Role: "worker", Name: "Frontend"},
		{Agent: "qwen", Model: "qwen3-coder", Role: "tests", Device: "mini"},
	}
	for _, c := range []struct {
		role, name, model   string
		agent, want, device string
	}{
		{"worker", "", "", "codex", "gpt-5", ""},
		{"", "frontend", "", "claude", "", ""},
		{"worker", "Frontend", "", "codex", "gpt-5", ""},
		{"tests", "", "", "qwen", "qwen3-coder", "mini"},
		{"tests", "", "opus", "qwen", "qwen3-coder", "mini"},
		{"", "Frontend", "opus", "claude", "opus", ""},
		{"nobody", "", "opus", "", "opus", ""},
	} {
		got := fromRoster(roster, MemberSpec{Model: c.model}, c.role, c.name)
		if got.Agent != c.agent || got.Model != c.want || got.Device != c.device {
			t.Errorf("role %q name %q model %q: %s / %s on %q, want %s / %s on %q", c.role, c.name, c.model,
				got.Agent, got.Model, got.Device, c.agent, c.want, c.device)
		}
	}
}
