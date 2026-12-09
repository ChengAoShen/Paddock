package agentcfg

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/modelinfo"
)

// The installed Codex loads the config Paddock wires, the window among it
// (model_context_window is a number to Codex: a wrong type fails at
// start). Starting it asks no model.
func TestCodexLoadsWiredWindow(t *testing.T) {
	bin, err := exec.LookPath("codex")
	if err != nil || testing.Short() {
		t.Skip("codex not installed, or -short")
	}
	e := sandbox(t)
	if _, err := Use(e, Find("codex"), Target{Model: "group/auto", Base: base, Key: "paddock", Gateway: true,
		Info: modelinfo.Info{Window: 131072}}, false); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(e.Home, ".codex")
	if b, _ := os.ReadFile(filepath.Join(home, "config.toml")); !strings.Contains(string(b), "model_context_window = 131072") {
		t.Fatalf("config:\n%s", b)
	}
	cmd := exec.Command(bin, "features", "list")
	cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("codex refused the wired config: %v\n%s", err, out)
	}
}

// Each program wired to a pool model is told its window (and, where it
// takes them, its reply limit, efforts and images) in its own config's
// words; a model whose window is not known is told modelinfo.Unknown.
func TestWiringsTellFacts(t *testing.T) {
	known := modelinfo.Info{Window: 272000, MaxOutput: 64000, Efforts: []string{"low", "high"}, Images: true}
	for id, want := range map[string][]string{
		"claude":   {`"CLAUDE_CODE_MAX_CONTEXT_TOKENS": "272000"`},
		"codex":    {"model_context_window = 272000"},
		"crush":    {`"context_window": 272000`, `"default_max_tokens": 64000`, `"can_reason": true`, `"supports_attachments": true`},
		"droid":    {`"maxContextLimit": 272000`, `"maxOutputTokens": 64000`, `"noImageSupport": false`},
		"goose":    {`"context_limit": 272000`, `"reasoning": true`},
		"kimi":     {"max_context_size = 272000", "max_output_size = 64000"},
		"opencode": {`"context": 272000`, `"output": 64000`, `"reasoning": true`, `"image"`},
		"pi":       {`"contextWindow": 272000`, `"maxTokens": 64000`, `"image"`},
		"openclaw": {`"contextWindow": 272000`, `"maxTokens": 64000`, `"image"`},
		"copilot":  {`"maxContextWindowTokens": 272000`, `"maxPromptTokens": 208000`, `"maxOutputTokens": 64000`, `"vision": true`},
		"qwen":     {"272000"},
		"hermes":   {"context_length: 272000"},
	} {
		t.Run(id, func(t *testing.T) {
			a := Find(id)
			for _, c := range []struct {
				in   modelinfo.Info
				want []string
			}{
				{known, want},
				{modelinfo.Info{}, []string{"128000"}},
			} {
				e := sandbox(t)
				ch, err := Use(e, a, Target{Model: "codex/gpt-6-luna", Base: base, Key: "paddock", Gateway: true, Info: c.in}, false)
				if err != nil {
					t.Fatal(err)
				}
				var all strings.Builder
				for _, x := range ch {
					all.Write(x.After)
				}
				for _, w := range c.want {
					if !strings.Contains(all.String(), w) {
						t.Errorf("%+v: no %s in\n%s", c.in, w, all.String())
					}
				}
			}
		})
	}
}

// Claude Code is told the largest window of the pool's models it does not
// know by name, and each model below it compacts at its own; a Claude
// model it knows gets an entry only where the pool's window is smaller
// than its own.
func TestClaudeFacts(t *testing.T) {
	list := []modelinfo.Listed{
		{ID: "claude/claude-opus-5-5", Window: 1000000},
		{ID: "copilot/claude-sonnet-4-5", Window: 128000}, // Copilot's prompt limit
		{ID: "codex/gpt-6-luna", Window: 272000},
		{ID: "google/gemini-3-pro", Window: 1048576},
		{ID: "Key/Small", Window: 64000},
		{ID: "key/unknown"},
		{ID: "group/auto", Window: 128000},
	}
	o := ClaudeFacts(list, "group/auto")
	if got := o.ClaudeEnv[claudeContextEnv]; got != "1000000" {
		t.Errorf("%s = %q", claudeContextEnv, got)
	}
	b, _ := json.Marshal(o.ClaudeSettings)
	want := `{"modelSettings":{"codex/gpt-6-luna":{"autoCompactWindow":272000},"copilot/claude-sonnet-4-5":{"autoCompactWindow":128000},` +
		`"group/auto":{"autoCompactWindow":128000},"key/small":{"autoCompactWindow":100000},"key/unknown":{"autoCompactWindow":128000}}}`
	if string(b) != want {
		t.Errorf("settings\n%s\nwant\n%s", b, want)
	}
	// a session on a model below 100K, which no auto-compact window can
	// hold, is told that window for every model
	if got := ClaudeFacts(list, "Key/Small").ClaudeEnv[claudeContextEnv]; got != "64000" {
		t.Errorf("on a 64K model: %s = %q", claudeContextEnv, got)
	}
	if o := ClaudeFacts([]modelinfo.Listed{{ID: "claude/claude-opus-5-5", Window: 1000000}}, "claude/claude-opus-5-5"); !o.IsZero() {
		t.Errorf("Claude models alone: %+v", o)
	}

	// The built-in driver takes them in its one --settings, beside the
	// gateway's env; the adapter in its SDK options' settings.
	var l Launch
	l.Meta = map[string]any{"paddock": map[string]any{"args": []string{"--settings", `{"outputStyle":"Concise"}`}}}
	l.Over("claude", "native", PoolOverrides("claude", map[string]string{"ANTHROPIC_BASE_URL": "http://gw"}))
	l.Over("claude", "native", o)
	args := l.Meta["paddock"].(map[string]any)["args"].([]string)
	if len(args) != 2 || !strings.Contains(args[1], `"outputStyle":"Concise"`) || !strings.Contains(args[1], `"ANTHROPIC_BASE_URL":"http://gw"`) ||
		!strings.Contains(args[1], `"CLAUDE_CODE_MAX_CONTEXT_TOKENS":"1000000"`) || !strings.Contains(args[1], `"modelSettings"`) {
		t.Errorf("native args %q", args)
	}
	var a Launch
	a.Over("claude", "", o)
	st := a.Meta["claudeCode"].(map[string]any)["options"].(map[string]any)["settings"].(map[string]any)
	if st["modelSettings"] == nil || st["env"].(map[string]any)[claudeContextEnv] != "1000000" {
		t.Errorf("adapter settings %v", st)
	}
}

// A model's facts as the gateway lists them; none from a gateway that
// cannot be asked.
func TestFactsAt(t *testing.T) {
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":[{"id":"codex/gpt-6-luna","context_window":272000,"reasoning_efforts":["low"]}]}`))
	}))
	defer gw.Close()
	if in := FactsAt(gw.URL, "codex/gpt-6-luna"); in.Window != 272000 || len(in.Efforts) != 1 {
		t.Errorf("listed: %+v", in)
	}
	if in := FactsAt(gw.URL, "x/y"); in.Window != 0 {
		t.Errorf("not listed: %+v", in)
	}
	gw.Close()
	if in := FactsAt(gw.URL, "codex/gpt-6-luna"); in.Window != 0 {
		t.Errorf("no gateway: %+v", in)
	}
}
