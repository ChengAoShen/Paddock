package agentcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The overrides go where each driver takes them: Claude Code's env into
// the one --settings the built-in driver passes (a second would replace
// the first) or the adapter's SDK settings; Codex's keys as -c or into
// CODEX_CONFIG, the launch's own keys kept.
func TestLaunchOver(t *testing.T) {
	on := true
	l := Apply("claude", "native", "opus", "", "", Settings{HooksOff: true, Compact: &Compact{Auto: &on}})
	l.Over("claude", "native", PoolOverrides("claude", map[string]string{"ANTHROPIC_BASE_URL": base}))
	args := l.Meta["paddock"].(map[string]any)["args"].([]string)
	n := 0
	for i, a := range args {
		if a == "--settings" {
			n++
			var st map[string]any
			if err := json.Unmarshal([]byte(args[i+1]), &st); err != nil {
				t.Fatal(err)
			}
			env, _ := st["env"].(map[string]any)
			if st["disableAllHooks"] != true || env["ANTHROPIC_BASE_URL"] != base || env["CLAUDE_CODE_USE_VERTEX"] != "" {
				t.Errorf("settings %s", args[i+1])
			}
		}
	}
	if n != 1 {
		t.Errorf("%d --settings in %q", n, args)
	}

	l = Apply("claude", "", "", "", "", Settings{})
	l.Over("claude", "", Overrides{ClaudeEnv: map[string]string{"ANTHROPIC_BASE_URL": AnthropicBase}})
	b, _ := json.Marshal(l.Meta)
	if string(b) != `{"claudeCode":{"options":{"settings":{"env":{"ANTHROPIC_BASE_URL":"https://api.anthropic.com"}}}}}` {
		t.Errorf("adapter %s", b)
	}

	l = Apply("codex", "native", "gpt-6-luna", "", "", Settings{})
	l.Over("codex", "native", PoolOverrides("codex", nil))
	if args := l.Meta["paddock"].(map[string]any)["args"].([]string); strings.Join(args, " ") != `-c model_provider="openai"` {
		t.Errorf("codex native %q", args)
	}
	l = Apply("codex", "", "gpt-6-luna", "", "", Settings{})
	l.Over("codex", "", Overrides{Codex: map[string]any{"model_provider": "openai", "model": "x"}})
	if c := l.JSONEnv["CODEX_CONFIG"]; c["model_provider"] != "openai" || c["model"] != "gpt-6-luna" {
		t.Errorf("codex adapter %v", c)
	}
}

// Overrides for a direct session only when the program's own config
// points at the gateway.
func TestDirectOverrides(t *testing.T) {
	e := sandbox(t)
	if o := DirectOverrides(e, "claude", base); !o.IsZero() {
		t.Fatalf("no config: %+v", o)
	}
	p := filepath.Join(e.Home, ".codex", "config.toml")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte("model = \"group/coding\"\nmodel_provider = \"paddock\"\n[model_providers.paddock]\nbase_url = \""+base+"/v1\"\n"), 0o600)
	if o := DirectOverrides(e, "codex", base); o.Codex["model_provider"] != "openai" {
		t.Fatalf("codex %+v", o)
	}
	if o := DirectOverrides(e, "codex", "http://127.0.0.1:9999"); !o.IsZero() {
		t.Fatalf("another gateway: %+v", o)
	}
}

func TestOwnModel(t *testing.T) {
	for _, c := range [][3]string{
		{"claude", "opus", "opus"}, {"claude", "claude/claude-opus-5-5", "claude-opus-5-5"}, {"claude", "codex/gpt-6-luna", ""},
		{"claude", "group/coding", ""}, {"codex", "codex/gpt-6-luna", "gpt-6-luna"}, {"opencode", "anthropic/claude-x", "anthropic/claude-x"},
	} {
		if got := OwnModel(c[0], c[1]); got != c[2] {
			t.Errorf("%s %s: %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
