package agentcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The overrides go where Paddock's drivers take them: Claude Code's env
// into the one --settings its driver passes (a second would replace the
// first); Codex's keys as -c.
func TestLaunchOver(t *testing.T) {
	on := true
	l := Apply("claude", "opus", "", "", Settings{HooksOff: true, Compact: &Compact{Auto: &on}})
	l.Over("claude", PoolOverrides("claude", map[string]string{"ANTHROPIC_BASE_URL": base}))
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

	l = Apply("codex", "gpt-6-luna", "", "", Settings{})
	l.Over("codex", PoolOverrides("codex", nil))
	if args := l.Meta["paddock"].(map[string]any)["args"].([]string); strings.Join(args, " ") != `-c model_provider="openai"` {
		t.Errorf("codex native %q", args)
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
