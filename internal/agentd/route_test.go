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

// launchOf starts a session of claude (direct or through the pool) and
// answers what the agent was started with, and the variables vars.
func launchOf(t *testing.T, m *Manager, direct bool, vars string) (string, string) {
	t.Helper()
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir(), Direct: direct, Pool: !direct})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Gateway == direct {
		t.Fatalf("direct %v, gateway %v", direct, meta.Gateway)
	}
	ch, _ := m.Events(ctx, meta.ID, 0)
	nextEvent(t, ch, isKind(EventReady))
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "launch " + vars}); err != nil {
		t.Fatal(err)
	}
	// Paddock's driver of Claude Code takes the overrides as the JSON of
	// its --settings argument: read here unquoted.
	return meta.ID, strings.ReplaceAll(until(t, m, ch, "", isKind(EventTurnEnd)), `\"`, `"`) + "\n"
}

// A direct session sees none of the gateway's variables the Hub's own
// environment carries (a Hub started from a shell that ran `paddock env`),
// the user's own kept; a pool session of Claude Code no cloud switch, which
// would take it past the gateway, and its gateway again over Claude Code's
// own settings.json (as --settings).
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

	_, direct := launchOf(t, m, true, vars)
	for _, want := range []string{"env ANTHROPIC_BASE_URL=\n", "env ANTHROPIC_AUTH_TOKEN=\n", "env ANTHROPIC_CUSTOM_HEADERS=\n",
		"env OPENAI_BASE_URL=https://proxy.example/v1", "env PADDOCK_CODEX_BASE_URL=\n", "env CLAUDE_CODE_USE_BEDROCK=1"} {
		if !strings.Contains(direct, want) {
			t.Errorf("direct: no %q in:\n%s", want, direct)
		}
	}
	if strings.Contains(direct, `"env"`) {
		t.Errorf("direct with its own settings: overrides given:\n%s", direct)
	}

	id, pool := launchOf(t, m, false, vars)
	for _, want := range []string{"env ANTHROPIC_BASE_URL=" + testGateway + "\n", "env ANTHROPIC_CUSTOM_HEADERS=x-paddock-session: " + id,
		"env CLAUDE_CODE_USE_BEDROCK=\n", `"ANTHROPIC_BASE_URL":"` + testGateway + `"`, `"CLAUDE_CODE_USE_BEDROCK":""`} {
		if !strings.Contains(pool, want) {
			t.Errorf("pool: no %q in:\n%s", want, pool)
		}
	}
}

// A direct session of a Claude Code whose own settings.json points at
// Paddock's gateway (`paddock use`) is put back on Claude's own endpoint
// and sign-in over it: the file is read, never written.
func TestDirectOverWiredSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	path := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	wired := `{"env":{"ANTHROPIC_BASE_URL":"` + testGateway + `","ANTHROPIC_AUTH_TOKEN":"paddock","ANTHROPIC_MODEL":"group/coding"}}`
	if err := os.WriteFile(path, []byte(wired), 0o600); err != nil {
		t.Fatal(err)
	}
	m := claudeFake(t)
	_, launch := launchOf(t, m, true, "")
	for _, want := range []string{`"ANTHROPIC_BASE_URL":"` + agentcfg.AnthropicBase + `"`, `"ANTHROPIC_AUTH_TOKEN":""`, `"ANTHROPIC_MODEL":""`} {
		if !strings.Contains(launch, want) {
			t.Errorf("no %q in:\n%s", want, launch)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != wired {
		t.Errorf("settings.json changed: %s", b)
	}
}

// A running direct session given a model only the pool has goes through
// the gateway for it (its own sign-in could not run it), on the same
// conversation, rather than set it in place.
func TestDirectSessionGoesThroughThePoolForAPoolModel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := claudeFake(t)
	id, _ := launchOf(t, m, true, "")
	meta, err := m.SetConfig(context.Background(), id, ConfigSetRequest{ID: "model", Value: "group/coding"})
	if err != nil || !meta.Gateway || meta.Model != "group/coding" {
		t.Fatalf("%+v %v", meta, err)
	}
}

// A default made direct while its model was the pool's: new sessions stay
// direct, on the program's own name for the model or its own default,
// rather than going through the pool unasked; a model asked for by name
// still decides.
func TestDirectDefaultWithPoolModel(t *testing.T) {
	m := newManager(t)
	for _, c := range []struct{ model, want string }{
		{"claude/claude-opus-5-5", "claude-opus-5-5"},
		{"group/coding", ""},
		{"deepseek/deepseek-v4", ""},
		{"opus", "opus"},
	} {
		if _, err := m.SetDefault("claude", agentcfg.Default{Model: c.model, Direct: true}); err != nil {
			t.Fatal(err)
		}
		req := m.fillDefaults(CreateRequest{Agent: "claude"})
		if route(req) != "direct" || req.Model != c.want {
			t.Errorf("%s: %s %q, want direct %q", c.model, route(req), req.Model, c.want)
		}
	}
	if r := route(m.fillDefaults(CreateRequest{Agent: "claude", Model: "group/coding"})); r != "pool" {
		t.Errorf("a pool model asked for: %s", r)
	}
	// Set up direct from the pool: the default's model becomes its own.
	if _, err := m.SetUp("codex", "pool", "codex/gpt-6-luna"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetUp("codex", "direct", ""); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Defaults(); d["codex"].Model != "gpt-6-luna" || !d["codex"].Direct {
		t.Errorf("codex default %+v", d["codex"])
	}
}
