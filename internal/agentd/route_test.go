package agentd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/agentcfg"
)

const testGateway = "http://127.0.0.1:3535"

// claudeFake is the fake agent as Claude Code (agentcfg.Apply's claude
// launch), given the gateway as Claude Code is.
func claudeFake(t *testing.T) *Manager {
	t.Helper()
	m := fakeAs(t, "claude", "")
	m.opts.Gateway = testGateway
	a, _ := m.reg.Get("claude")
	a.GatewayEnv = map[string]string{"ANTHROPIC_BASE_URL": "{gateway}", "ANTHROPIC_CUSTOM_HEADERS": "x-paddock-session: {session}"}
	m.reg.Add(a)
	return m
}

// launchOf starts a session of claude through the pool and answers what
// the agent was started with, and the variables vars.
func launchOf(t *testing.T, m *Manager, vars string) (string, string) {
	t.Helper()
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir(), Pool: true})
	if err != nil {
		t.Fatal(err)
	}
	if !meta.Gateway {
		t.Fatalf("not through the pool: %+v", meta)
	}
	ch, _ := m.Events(ctx, meta.ID, 0)
	nextEvent(t, ch, isKind(EventReady))
	return meta.ID, launchVars(t, m, meta.ID, ch, vars)
}

// launchVars asks the running session id what its agent was started
// with, and the variables vars.
func launchVars(t *testing.T, m *Manager, id string, ch <-chan Event, vars string) string {
	t.Helper()
	if err := m.Prompt(context.Background(), id, PromptRequest{Text: "launch " + vars}); err != nil {
		t.Fatal(err)
	}
	// Paddock's driver of Claude Code takes the overrides as the JSON of
	// its --settings argument: read here unquoted.
	return strings.ReplaceAll(until(t, m, ch, "", isKind(EventTurnEnd)), `\"`, `"`) + "\n"
}

// A pool session of Claude Code gets no cloud switch the Hub's own
// environment carries, which would take it past the gateway, and its
// gateway again over Claude Code's own settings.json (as --settings).
func TestSessionKeepsItsWay(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	for k, v := range map[string]string{
		"ANTHROPIC_BASE_URL": testGateway, "ANTHROPIC_AUTH_TOKEN": "paddock", "ANTHROPIC_CUSTOM_HEADERS": "x-paddock-session: other",
		"OPENAI_BASE_URL": "https://proxy.example/v1", "PADDOCK_CODEX_BASE_URL": testGateway + "/s/x/v1", "CLAUDE_CODE_USE_BEDROCK": "1",
	} {
		t.Setenv(k, v)
	}
	vars := "ANTHROPIC_BASE_URL ANTHROPIC_AUTH_TOKEN ANTHROPIC_CUSTOM_HEADERS OPENAI_BASE_URL PADDOCK_CODEX_BASE_URL CLAUDE_CODE_USE_BEDROCK"
	m := claudeFake(t)
	id, pool := launchOf(t, m, vars)
	for _, want := range []string{"env ANTHROPIC_BASE_URL=" + testGateway + "\n", "env ANTHROPIC_CUSTOM_HEADERS=x-paddock-session: " + id,
		"env CLAUDE_CODE_USE_BEDROCK=\n", `"ANTHROPIC_BASE_URL":"` + testGateway + `"`, `"CLAUDE_CODE_USE_BEDROCK":""`} {
		if !strings.Contains(pool, want) {
			t.Errorf("pool: no %q in:\n%s", want, pool)
		}
	}
}

// A direct Claude Code session of 0.0.22 (its meta without gateway, on an
// account home of Paddock's) is listed as through the pool, and resumed
// there: the same conversation, the gateway given, the account's home
// not. Its record is read without error, the account read past.
func TestOldDirectSessionGoesOnThroughThePool(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	m := claudeFake(t)
	ctx := context.Background()
	id, _ := launchOf(t, m, "")
	conv := m.get(id).Meta().ACPSession
	if err := m.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	// as 0.0.22 wrote it
	meta, err := m.store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	meta.Gateway = false
	if err := m.store.Save(meta); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(t.TempDir(), "accounts", "claude", "max")
	path := filepath.Join(m.store.Dir(id), "meta.json")
	b, _ := os.ReadFile(path)
	old := strings.Replace(string(b), "{", `{"account":{"kind":"claude","key":"claude/max","label":"Max","home":"`+home+`","pinned":true},`, 1)
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := m.Session(id); err != nil || !got.Gateway {
		t.Fatalf("listed as %+v %v", got, err)
	}
	if _, err := m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	ch, _ := m.Events(ctx, id, lastSeq(t, m, id))
	waitStatus(t, m, id, StatusIdle)
	launch := launchVars(t, m, id, ch, "ANTHROPIC_BASE_URL CLAUDE_CONFIG_DIR")
	if !strings.Contains(launch, "env ANTHROPIC_BASE_URL="+testGateway+"\n") || strings.Contains(launch, home) {
		t.Errorf("resumed with:\n%s", launch)
	}
	if got := m.get(id).Meta(); !got.Gateway || got.ACPSession != conv {
		t.Fatalf("resumed as %+v, conversation was %q", got, conv)
	}
	if saved, _ := m.store.Load(id); !saved.Gateway {
		t.Fatal("the move to the pool was not kept")
	}
}

// A default made direct in 0.0.22 (its model the pool's or its own):
// new sessions of Claude Code and Codex go through the pool on that model
// as it is (0.0.23); a set-up to direct from an older app changes nothing.
func TestDirectDefaultWithPoolModel(t *testing.T) {
	m := newManager(t)
	for _, model := range []string{"claude/claude-opus-5-5", "group/coding", "deepseek/deepseek-v4", "opus"} {
		if _, err := m.SetDefault("claude", agentcfg.Default{Model: model, Direct: true}); err != nil {
			t.Fatal(err)
		}
		req := m.fillDefaults(CreateRequest{Agent: "claude"})
		if route(req) != "pool" || req.Model != model {
			t.Errorf("%s: %s %q, want pool", model, route(req), req.Model)
		}
	}
	if _, err := m.SetUp("codex", "pool", "codex/gpt-6-luna"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetUp("codex", "direct", ""); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Defaults(); d["codex"].Model != "codex/gpt-6-luna" || d["codex"].Direct {
		t.Errorf("codex default %+v", d["codex"])
	}
}
