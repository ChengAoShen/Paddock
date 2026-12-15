package agentd

import (
	"testing"

	"paddock/internal/codexcat"
)

// A Codex session asked for a group (group/auto, as a default or a
// delegate left it) runs on the pool's newest Codex sol model instead;
// one the pool does not serve leaves the group, and other programs keep
// theirs.
func TestCodexNeverRunsAGroup(t *testing.T) {
	m := newManager(t)
	m.opts.Gateway = fakeModels(t)
	old := newestCodexSol
	t.Cleanup(func() { newestCodexSol = old })
	newestCodexSol = func() string { return "gpt-6-luna" }

	if got := m.fillDefaults(CreateRequest{Agent: "codex", Model: "group/auto"}); got.Model != "codex/gpt-6-luna" {
		t.Fatalf("codex on group/auto runs %q", got.Model)
	}
	if got := m.fillDefaults(CreateRequest{Agent: "claude", Model: "group/auto"}); got.Model != "group/auto" {
		t.Fatalf("claude's group changed to %q", got.Model)
	}
	if got := m.fillDefaults(CreateRequest{Agent: "codex", Model: "claude/claude-opus-5-5"}); got.Model != "claude/claude-opus-5-5" {
		t.Fatalf("a concrete model changed to %q", got.Model)
	}
	// none asked and no default: direct (0.0.22), on Codex's own default
	if got := m.fillDefaults(CreateRequest{Agent: "codex"}); got.Model != "" || !got.Direct {
		t.Fatalf("codex with no model runs %q (direct %v)", got.Model, got.Direct)
	}
	// through the pool with none asked: not left to Codex, which would
	// take the catalog's first entry, group/auto
	if got := m.fillDefaults(CreateRequest{Agent: "codex", Pool: true}); got.Model != "codex/gpt-6-luna" || !got.Pool {
		t.Fatalf("codex in the pool with no model runs %q (pool %v)", got.Model, got.Pool)
	}
	if got := m.fillDefaults(CreateRequest{Agent: "codex", Direct: true}); got.Model != "" {
		t.Fatalf("a direct codex session was given %q", got.Model)
	}
	newestCodexSol = func() string { return "gpt-9-sol" } // not in the pool
	if got := m.fillDefaults(CreateRequest{Agent: "codex", Model: "group/auto"}); got.Model != "group/auto" {
		t.Fatalf("a model the pool lacks was picked: %q", got.Model)
	}
}

func TestOwnNewest(t *testing.T) {
	own := codexcat.Own{
		"gpt-6.1-sol":   {"priority": float64(6), "visibility": "list"},
		"gpt-6.2-sol":   {"priority": float64(2), "visibility": "list"},
		"gpt-6.3-astra": {"priority": float64(1), "visibility": "list"},
		"gpt-7-sol":     {"priority": float64(0), "visibility": "hide"},
	}
	if got := own.Newest("sol"); got != "gpt-6.2-sol" {
		t.Fatalf("Newest(sol) = %q", got)
	}
}
