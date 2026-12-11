package agentd

import (
	"context"
	"testing"

	"paddock/internal/agentcfg"
)

// A config-wired program that cannot take an arbitrary pool model per
// session (e.g. Qwen wired to one model via its config) records the model
// it is actually wired to, not a mismatched model asked for by a caller or
// delegation.
func TestWiredConfigProgramRecordsWiredModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	m := fakeAs(t, "qwen", "")
	m.opts.Gateway = "http://127.0.0.1:41999"

	a := agentcfg.Find("qwen")
	if a == nil {
		t.Fatal("qwen not in agentcfg")
	}
	if _, err := agentcfg.Use(m.defaultsEnv(), a, agentcfg.Target{
		Model:   "group/auto",
		Gateway: true,
		Base:    m.opts.Gateway,
		Key:     "paddock",
	}, false); err != nil {
		t.Fatalf("wire qwen: %v", err)
	}

	meta, err := m.Create(context.Background(), CreateRequest{
		Agent: "qwen",
		Dir:   t.TempDir(),
		Model: "claude/claude-sonnet-5-5",
		Pool:  true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if meta.Model != "group/auto" {
		t.Fatalf("meta.Model = %q, want wired model %q", meta.Model, "group/auto")
	}
}
