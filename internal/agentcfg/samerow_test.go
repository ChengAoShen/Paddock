package agentcfg

import "testing"

// Claude Code 2.1.340's rows, as its adapter reports them through the pool.
var claudeRows = []Row{
	{"default", "Default (recommended)"}, {"opus", "Opus 5.5"}, {"claude-fable-5-2[1m]", "Fable 5.2"},
	{"sonnet", "Sonnet 5.5"}, {"haiku", "Haiku 5.5"}, {"codex/gpt-5.6-luna", "codex/gpt-5.6-luna"},
}

func TestSameModelRow(t *testing.T) {
	for ref, want := range map[string]string{
		"claude/claude-opus-5-5":           "opus",
		"claude/claude-sonnet-5-5":         "sonnet",
		"claude/claude-haiku-5-5":          "haiku",
		"claude/claude-fable-5-2":          "claude-fable-5-2[1m]",
		"claude/claude-opus-5-1":           "", // another version: not the opus row
		"codex/gpt-5.6-luna":               "", // not a Claude model
		"antigravity/claude-opus-5-5-high": "",
		"group/fast":                       "",
		"opus":                             "",
	} {
		got, ok := SameModelRow(claudeRows, ref)
		if got != want || ok != (want != "") {
			t.Errorf("SameModelRow(%q) = %q, %v; want %q", ref, got, ok, want)
		}
	}
	// A row by the id itself wins over an alias of the same model.
	rows := append([]Row{{"claude-opus-5-5", "claude-opus-5-5"}}, claudeRows...)
	if got, _ := SameModelRow(rows, "claude/claude-opus-5-5"); got != "claude-opus-5-5" {
		t.Errorf("exact row: %q", got)
	}
}
