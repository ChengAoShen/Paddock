package agentd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
)

// fakeAs is the fake agent registered as id (claude, codex: what
// agentcfg.Apply gives that program), offering models besides its own.
func fakeAs(t *testing.T, id, models string) *Manager {
	t.Helper()
	m := fakeWith(t, map[string]string{acptest.ModelsEnv: models})
	a, _ := m.reg.Get("fake")
	a.ID = id
	m.reg.Add(a)
	return m
}

// started creates a pooled session of agent on model and reads it to its
// ready event; it returns the session's id, the notices before ready and
// what the agent was launched with and set since ("launch").
func started(t *testing.T, m *Manager, agent, model string) (id string, notices []map[string]any, launch string) {
	t.Helper()
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: agent, Dir: t.TempDir(), Model: model, Pool: true})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	nextEvent(t, ch, func(e Event) bool {
		if e.Kind == EventNotice {
			var n map[string]any
			_ = json.Unmarshal(e.Data, &n)
			notices = append(notices, n)
		}
		return e.Kind == EventReady
	})
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "launch"}); err != nil {
		t.Fatal(err)
	}
	return meta.ID, notices, until(t, m, ch, "", isKind(EventTurnEnd))
}

func setLine(launch string) string {
	for _, l := range strings.Split(launch, "\n") {
		if s, ok := strings.CutPrefix(l, "set: "); ok {
			return s
		}
	}
	return ""
}

// The Claude adapter takes a pool model at launch, as the SDK's model
// option: no row of its own is chosen for it and nothing is said.
func TestPoolModelAtLaunch(t *testing.T) {
	m := fakeAs(t, "claude", "")
	id, notices, launch := started(t, m, "claude", "claude/claude-opus-5-5")
	if len(notices) > 0 {
		t.Errorf("notices %v", notices)
	}
	if !strings.Contains(launch, `"claudeCode":{"options":{"model":"claude/claude-opus-5-5"}}`) {
		t.Errorf("not launched on the pool model:\n%s", launch)
	}
	if s := setLine(launch); strings.Contains(s, "model=") {
		t.Errorf("model set after launch: %s", s)
	}
	if meta, _ := m.Session(id); meta.Model != "claude/claude-opus-5-5" {
		t.Errorf("model %q", meta.Model)
	}
}

// A pool model whose model the agent offers is set as that row: Codex's
// gpt-6-luna for codex/gpt-6-luna, launched on the ref too or not; a row
// Paddock's wiring named (paddock/<ref>) likewise.
func TestPoolModelTakesOfferedRow(t *testing.T) {
	for _, c := range []struct{ agent, models, model, want string }{
		{"codex", "gpt-6.2-sol,gpt-6-luna", "codex/gpt-6-luna", "gpt-6-luna"},
		{"fake", "gpt-6.2-sol,gpt-6-luna", "codex/gpt-6-luna", "gpt-6-luna"},
		{"fake", "paddock/claude/claude-opus-5-5", "claude/claude-opus-5-5", "paddock/claude/claude-opus-5-5"},
	} {
		m := fakeAs(t, c.agent, c.models)
		id, notices, launch := started(t, m, c.agent, c.model)
		if len(notices) > 0 {
			t.Errorf("%s %s: notices %v", c.agent, c.model, notices)
		}
		if s := setLine(launch); s != "model="+c.want {
			t.Errorf("%s %s: set %q, want model=%s", c.agent, c.model, s, c.want)
		}
		if meta, _ := m.Session(id); meta.Model != c.model {
			t.Errorf("%s: model %q", c.agent, meta.Model)
		}
	}
}

// An alias row is not taken for a model it may not run (the fake offers
// no resolved ids), and a model nothing runs is said once, plainly, by
// its own name: the session shows the model the agent runs.
func TestModelRefused(t *testing.T) {
	m := fakeAs(t, "fake", "opus")
	id, notices, launch := started(t, m, "fake", "claude/claude-opus-5-5")
	if len(notices) != 1 {
		t.Fatalf("notices %v", notices)
	}
	msg, _ := notices[0]["message"].(string)
	if msg != "Fake could not be set to claude-opus-5-5; it is running on Fake Small" {
		t.Errorf("notice %q", msg)
	}
	if r, _ := notices[0]["model"].(map[string]any); r["agent"] != "Fake" || r["asked"] != "claude-opus-5-5" || r["actual"] != "Fake Small" {
		t.Errorf("notice's model %v", notices[0]["model"])
	}
	if s := setLine(launch); s != "" {
		t.Errorf("set %q", s)
	}
	if meta, _ := m.Session(id); meta.Model != "fake-small" {
		t.Errorf("shown model %q, want the one it runs", meta.Model)
	}
}

// In place: a pool model is the row that runs it; one no row runs is
// refused for an adapter (the conversation is handed over instead), and an
// own model switches as before.
func TestSetModelInPlace(t *testing.T) {
	m := fakeAs(t, "fake", "gpt-6-luna")
	id, _, _ := started(t, m, "fake", "fake-small")
	ctx := context.Background()
	meta, err := m.SetConfig(ctx, id, ConfigSetRequest{ID: "model", Value: "codex/gpt-6-luna"})
	if err != nil || meta.Model != "codex/gpt-6-luna" {
		t.Fatalf("pool model with a row: %q %v", meta.Model, err)
	}
	if _, err := m.SetConfig(ctx, id, ConfigSetRequest{ID: "model", Value: "claude/claude-opus-5-5"}); err == nil ||
		!strings.Contains(err.Error(), "Fake cannot switch to claude/claude-opus-5-5 in place") {
		t.Fatalf("pool model without a row: %v", err)
	}
	if meta, err := m.SetConfig(ctx, id, ConfigSetRequest{ID: "model", Value: "fake-large"}); err != nil || meta.Model != "fake-large" {
		t.Fatalf("own model: %q %v", meta.Model, err)
	}
	if err := m.Prompt(ctx, id, PromptRequest{Text: "launch"}); err != nil {
		t.Fatal(err)
	}
	ch, _ := m.Events(ctx, id, lastSeq(t, m, id))
	if s := setLine(until(t, m, ch, "", isKind(EventTurnEnd))); s != "model=fake-small,model=gpt-6-luna,model=fake-large" {
		t.Errorf("set %q", s)
	}
}
