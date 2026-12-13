package client

import (
	"reflect"
	"slices"
	"testing"
)

func ids(ms []ModelInfo) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}

// The pickers offer what a program can run: its own models as it reported
// them, every pool model for Claude Code and Codex (they take any at
// launch), and for another agent only the pool model its config is wired
// to; a direct session none of the pool's.
func TestRunnableModels(t *testing.T) {
	pool := modelList([]string{"claude/claude-opus-5-5", "codex/gpt-6-luna"}, []Group{{ID: "coding"}})
	w := &Workspace{Models: pool, Defaults: map[string]AgentDefault{
		"opencode": {Model: "codex/gpt-6-luna"},
		"kimi":     {Model: "codex/gpt-6-luna", Direct: true},
	}, Programs: []Program{
		{ID: "claude", Icon: "claudecode", Reported: &AgentReported{Models: []ModelOption{{Value: "default"}, {Value: "opus"}}}},
		{ID: "opencode", Icon: "opencode", Reported: &AgentReported{Models: []ModelOption{{Value: "anthropic/claude-sonnet-4"}}}},
	}}
	for _, c := range []struct {
		program string
		want    []string
	}{
		{"claude", []string{"default", "opus", "group/coding", "claude/claude-opus-5-5", "codex/gpt-6-luna"}},
		{"codex", []string{"group/coding", "claude/claude-opus-5-5", "codex/gpt-6-luna"}},
		{"opencode", []string{"anthropic/claude-sonnet-4", "codex/gpt-6-luna"}},
		{"kimi", nil},
		{"goose", nil},
	} {
		if got := ids(RunnableModels(w, c.program)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.program, got, c.want)
		}
	}
	if got := PoolModelsFor(w, "claude", false); got != nil {
		t.Errorf("a direct session is offered %q", ids(got))
	}
}

// A pool model is the session's own row of that model (the same rule as
// agentd's), and switches in place through a built-in driver only.
func TestModelRowForAndInPlace(t *testing.T) {
	rows := []ModelOption{{Value: "gpt-6.2-sol"}, {Value: "gpt-6-luna"}}
	if v, ok := ModelRowFor(rows, "codex/gpt-6-luna"); !ok || v != "gpt-6-luna" {
		t.Errorf("codex ref: %q %v", v, ok)
	}
	if _, ok := ModelRowFor([]ModelOption{{Value: "opus"}}, "claude/claude-opus-5-5"); ok {
		t.Error("an alias row taken for an id")
	}
	// Claude Code through the pool switches to any pool model itself, by
	// either driver; Codex's adapter only to its rows; never a direct or
	// held session.
	if !PoolModelInPlace(Agent{Program: "claude", Driver: "native"}) || !PoolModelInPlace(Agent{Program: "claude"}) ||
		PoolModelInPlace(Agent{Program: "codex"}) || PoolModelInPlace(Agent{Program: "claude", Direct: true}) ||
		PoolModelInPlace(Agent{Program: "claude", Only: "claude"}) || PoolModelInPlace(Agent{Program: "codex", Driver: "native", Direct: true}) {
		t.Error("PoolModelInPlace")
	}
	cc := []ModelOption{{Value: "default", Name: "Default (recommended)"}, {Value: "opus", Name: "Opus 5.5"}, {Value: "sonnet", Name: "Sonnet 5.5"}, {Value: "codex/gpt-5.6-luna", Name: "codex/gpt-5.6-luna"}}
	if v, ok := SameModelRow(cc, "claude/claude-opus-5-5"); !ok || v != "opus" {
		t.Errorf("same model row %q %v", v, ok)
	}
	for model, want := range map[string]string{"claude/claude-opus-5-5": "Opus 5.5", "sonnet": "Sonnet 5.5", "codex/gpt-5.6-luna": "gpt-5.6-luna",
		"codex/gpt-6-sol": "gpt-6-sol", "group/fast": "group/fast", "": ""} {
		if got := ModelLabel(cc, model); got != want {
			t.Errorf("ModelLabel(%q) = %q, want %q", model, got, want)
		}
	}
}

// agentd's notice that the agent could not be put on the session's model
// is a warning line naming the model asked for and the one it runs.
func TestFoldModelRefused(t *testing.T) {
	f := newFolder()
	f.event("notice", map[string]any{"message": "Codex could not be set to gpt-9; it is running on GPT-6.2 Sol",
		"model": map[string]string{"agent": "Codex", "asked": "gpt-9", "actual": "GPT-6.2 Sol"}})
	f.event("notice", map[string]any{"message": "something else"})
	if len(f.c.items) != 2 {
		t.Fatalf("%d items", len(f.c.items))
	}
	n := f.c.items[0].Note
	if n == nil || n.Kind != "model_refused" || n.Severity != "warning" || n.Agent != "Codex" || n.Title != "gpt-9" || n.Detail != "GPT-6.2 Sol" {
		t.Fatalf("note %+v", n)
	}
	if f.c.items[1].Note != nil || f.c.items[1].Text != "something else" {
		t.Fatalf("plain notice %+v", f.c.items[1])
	}
}

// A notice that names a note of Paddock's own (the team's tools given to
// a program started again for them) is a quiet info line.
func TestFoldPaddockNote(t *testing.T) {
	f := newFolder()
	f.event("notice", map[string]any{"message": "Team tools connected", "note": "team_tools"})
	if len(f.c.items) != 1 {
		t.Fatalf("%d items", len(f.c.items))
	}
	if n := f.c.items[0].Note; n == nil || n.Kind != "team_tools" || n.Severity != "info" || n.Title != "Team tools connected" {
		t.Fatalf("note %+v", n)
	}
}

func TestNativeModelsBeforeFirstLaunch(t *testing.T) {
	w := &Workspace{
		Programs: []Program{{ID: "claude", Icon: "claudecode"}},
		Models:   modelList([]string{"antigravity/claude-sonnet-4-6"}, nil),
	}
	for _, list := range [][]ModelInfo{OwnModels(w, "claude"), RunnableModels(w, "claude")} {
		if !slices.Contains(ids(list), "claude-sonnet-5-5") {
			t.Fatalf("native Sonnet missing: %v", ids(list))
		}
	}
}
