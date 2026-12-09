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

// readyModel reads the session's events to its next ready event and says
// the model the agent then runs, with the notices before it.
func readyModel(t *testing.T, ch <-chan Event) (model string, notices []string) {
	t.Helper()
	ev := nextEvent(t, ch, func(e Event) bool {
		if e.Kind == EventNotice {
			var n map[string]any
			_ = json.Unmarshal(e.Data, &n)
			msg, _ := n["message"].(string)
			notices = append(notices, msg)
		}
		return e.Kind == EventReady
	})
	var r struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(ev.Data, &r)
	return r.Model, notices
}

// After Stop and Resume the agent runs the session's model again, for an
// own model, a pool model the adapter took at launch, and a pool model
// that is one of the agent's own rows; nothing is said.
func TestResumeKeepsModel(t *testing.T) {
	for _, c := range []struct{ agent, models, model, want string }{
		{"fake", "", "fake-large", "fake-large"},
		{"claude", "", "claude/claude-haiku-5-5", "claude/claude-haiku-5-5"},
		{"codex", "gpt-6.2-sol,gpt-6-luna", "codex/gpt-6-luna", "gpt-6-luna"},
		{"codex", "gpt-6.2-sol,gpt-6-luna", "gpt-6-luna", "gpt-6-luna"},
	} {
		m := fakeAs(t, c.agent, c.models)
		id, _, _ := started(t, m, c.agent, c.model)
		ctx := context.Background()
		if err := m.Stop(ctx, id); err != nil {
			t.Fatal(err)
		}
		waitStatus(t, m, id, StatusStopped)
		seq := lastSeq(t, m, id)
		if _, err := m.Resume(ctx, id); err != nil {
			t.Fatal(err)
		}
		ch, err := m.Events(ctx, id, seq)
		if err != nil {
			t.Fatal(err)
		}
		got, notices := readyModel(t, ch)
		if got != c.want || len(notices) > 0 {
			t.Errorf("%s %s: resumed on %q (notices %q), want %q", c.agent, c.model, got, notices, c.want)
		}
		if meta, _ := m.Session(id); meta.Model != c.model {
			t.Errorf("%s: recorded model %q", c.agent, meta.Model)
		}
	}
}

// An adapter launched on a pool model that says it runs another row (the
// Claude adapter does when ANTHROPIC_MODEL names one, or a resumed
// transcript's model) is put back on the session's model by its id; when
// it refuses, one notice names the model it runs and the session records
// that one.
func TestLaunchModelPutBack(t *testing.T) {
	m := fakeWith(t, map[string]string{acptest.LaunchModelEnv: "fake-large"})
	a, _ := m.reg.Get("fake")
	a.ID = "claude"
	m.reg.Add(a)
	id, notices, launch := started(t, m, "claude", "claude/claude-haiku-5-5")
	if len(notices) > 0 || setLine(launch) != "model=claude/claude-haiku-5-5" {
		t.Errorf("not put back: notices %v, set %q", notices, setLine(launch))
	}
	if meta, _ := m.Session(id); meta.Model != "claude/claude-haiku-5-5" {
		t.Errorf("model %q", meta.Model)
	}

	m = fakeWith(t, map[string]string{acptest.LaunchModelEnv: "fake-large", acptest.RefuseUnlistedEnv: "1"})
	a, _ = m.reg.Get("fake")
	a.ID = "claude"
	m.reg.Add(a)
	id, notices, _ = started(t, m, "claude", "claude/claude-haiku-5-5")
	if len(notices) != 1 || notices[0]["message"] != "Fake could not be set to claude-haiku-5-5; it is running on Fake Large" {
		t.Errorf("notices %v", notices)
	}
	if meta, _ := m.Session(id); meta.Model != "fake-large" {
		t.Errorf("recorded model %q, want the one it runs", meta.Model)
	}
}

// An agent started by a Paddock that runs inside Claude Code is no child
// of that Claude Code session: none of its marks reach the agent (a child
// takes the session's model and keeps no transcript), nor the
// environment's ANTHROPIC_MODEL when the session names its model.
func TestAgentIsNoChildOfClaudeCode(t *testing.T) {
	for k, v := range map[string]string{"CLAUDE_CODE_SESSION_ID": "outer", "CLAUDE_CODE_CHILD_SESSION": "1", "CLAUDE_EFFORT": "max",
		"CLAUDE_CODE_MESSAGING_SOCKET": "/x", "CLAUDECODE": "1", "ANTHROPIC_MODEL": "opus", "CLAUDE_CODE_USE_BEDROCK": "kept"} {
		t.Setenv(k, v)
	}
	m := fakeAs(t, "fake", "")
	id, _, _ := started(t, m, "fake", "fake-large")
	ctx := context.Background()
	ch, _ := m.Events(ctx, id, lastSeq(t, m, id))
	if err := m.Prompt(ctx, id, PromptRequest{Text: "launch CLAUDE_CODE_SESSION_ID CLAUDE_CODE_CHILD_SESSION CLAUDE_EFFORT CLAUDE_CODE_MESSAGING_SOCKET CLAUDECODE ANTHROPIC_MODEL CLAUDE_CODE_USE_BEDROCK"}); err != nil {
		t.Fatal(err)
	}
	text := until(t, m, ch, "", isKind(EventTurnEnd))
	for _, want := range []string{"env CLAUDE_CODE_SESSION_ID=\n", "env CLAUDE_CODE_CHILD_SESSION=\n", "env CLAUDE_EFFORT=\n",
		"env CLAUDE_CODE_MESSAGING_SOCKET=\n", "env CLAUDECODE=\n", "env ANTHROPIC_MODEL=\n", "env CLAUDE_CODE_USE_BEDROCK=kept"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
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
	if s := setLine(until(t, m, ch, "", isKind(EventTurnEnd))); s != "model=gpt-6-luna,model=fake-large" {
		t.Errorf("set %q", s)
	}
}

// Claude Code through the pool switches in place to any pool model (F1,
// F2): its own row of the same model (claude/claude-opus-5-5 is its
// claude-opus-5-5[1m] row), any other by its name, and back to a row of
// its own; never "start a new session on it".
func TestClaudeCodeSwitchesPoolModelsInPlace(t *testing.T) {
	m := fakeAs(t, "claude", "claude-opus-5-5[1m]")
	id, _, _ := started(t, m, "claude", "fake-small")
	ctx := context.Background()
	for _, model := range []string{"claude/claude-opus-5-5", "codex/gpt-5.6-luna", "fake-large"} {
		if meta, err := m.SetConfig(ctx, id, ConfigSetRequest{ID: "model", Value: model}); err != nil || meta.Model != model {
			t.Fatalf("%s: %q %v", model, meta.Model, err)
		}
	}
	if err := m.Prompt(ctx, id, PromptRequest{Text: "launch"}); err != nil {
		t.Fatal(err)
	}
	ch, _ := m.Events(ctx, id, lastSeq(t, m, id))
	if s := setLine(until(t, m, ch, "", isKind(EventTurnEnd))); s != "model=claude-opus-5-5[1m],model=codex/gpt-5.6-luna,model=fake-large" {
		t.Errorf("set %q", s)
	}
	// A direct Claude Code session's own sign-in serves no pool model.
	d, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir(), Model: "fake-small", Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, d.ID, StatusIdle)
	if _, err := m.SetConfig(ctx, d.ID, ConfigSetRequest{ID: "model", Value: "codex/gpt-5.6-luna"}); err == nil {
		t.Error("a direct session took a pool model in place")
	}
}
