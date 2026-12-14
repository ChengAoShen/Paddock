package codexcat

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// own is a small catalog of Codex's own, in its shape.
func own(t *testing.T) Own {
	t.Helper()
	entry := func(slug string, window int, efforts ...string) map[string]any {
		var ls []any
		for _, e := range efforts {
			ls = append(ls, map[string]any{"effort": e, "description": ""})
		}
		return map[string]any{"slug": slug, "display_name": strings.ToUpper(slug), "context_window": float64(window),
			"supported_reasoning_levels": ls, "base_instructions": "You are " + slug + "."}
	}
	b, _ := json.Marshal(map[string]any{"models": []any{
		entry("gpt-5.5", 272000, "low", "medium", "high", "xhigh"),
		entry("gpt-6", 400000, "low", "medium", "high"),
		entry("gpt-6-luna", 272000, "low", "medium", "high", "xhigh", "max"),
	}})
	return parse(b)
}

func TestMatch(t *testing.T) {
	o := own(t)
	for id, want := range map[string]string{
		"gpt-5.5":                "gpt-5.5",
		"gpt-5.5-x":              "gpt-5.5",    // a dated or renamed one takes its model's
		"copilot/gpt-5.5":        "gpt-5.5",    // one namespace is looked past
		"gpt-6-luna-mini":        "gpt-6-luna", // the longest
		"gpt-6-sol":              "gpt-6",
		"a/b/gpt-5.5":            "", // two are not
		"GPT-5.5":                "", // nor another case
		"group/auto":             "",
		"claude/claude-opus-5-5": "",
	} {
		if got := o.Match(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

func entries(t *testing.T, b []byte) map[string]map[string]any {
	t.Helper()
	var c struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for i, e := range c.Models {
		if p, _ := num(e["priority"]); p != i+1 {
			t.Errorf("%v: priority %v at %d", e["slug"], e["priority"], i)
		}
		out[e["slug"].(string)] = e
	}
	return out
}

func efforts(e map[string]any) []string {
	var out []string
	for _, l := range e["supported_reasoning_levels"].([]any) {
		out = append(out, l.(map[string]any)["effort"].(string))
	}
	return out
}

func TestCatalog(t *testing.T) {
	claude := []string{"low", "medium", "high", "xhigh", "max"}
	ms := []Model{
		{ID: "claude/claude-opus-5-5", Window: 1000000, Efforts: claude},
		{ID: "claude/claude-haiku-4-5", Window: 200000, Efforts: claude},
		{ID: "codex/gpt-6-luna"},
		{ID: "keys/deepseek-v4"},
		{ID: "group/auto", Members: []string{"claude/claude-opus-5-5", "codex/gpt-6-luna", "keys/deepseek-v4"}},
		{ID: "group/best", Members: []string{"claude/claude-opus-5-5", "claude/claude-haiku-4-5", "codex/gpt-6-luna"}},
		{ID: "group/none"},
	}
	es := entries(t, Catalog(ms, own(t)))
	if len(es) != len(ms) {
		t.Fatalf("%d entries: %v", len(es), es)
	}

	// A model of the codex provider is Codex's own, under its own slug.
	luna := es["gpt-6-luna"]
	if luna == nil || luna["base_instructions"] != "You are gpt-6-luna." || luna["display_name"] != "GPT-6-LUNA" {
		t.Errorf("gpt-6-luna: %v", luna)
	}
	// Any other: Codex's prompt for a model it doesn't know, the window
	// the gateway knows or Unknown, the efforts it says.
	opus := es["claude/claude-opus-5-5"]
	if opus["base_instructions"] != Prompt || opus["context_window"] != float64(1000000) || !slices.Equal(efforts(opus), claude) ||
		opus["default_reasoning_level"] != "medium" {
		t.Errorf("opus: %v", opus)
	}
	ds := es["keys/deepseek-v4"]
	if ds["context_window"] != float64(Unknown) || len(efforts(ds)) != 0 || ds["default_reasoning_level"] != nil {
		t.Errorf("deepseek: %v", ds)
	}
	// Codex's tool search on, or every MCP tool's schema rides on every
	// request (#258); the gateway serves it to any model as a function
	for _, e := range []map[string]any{opus, ds} {
		if e["supports_search_tool"] != true {
			t.Errorf("no tool search: %v", e["slug"])
		}
	}
	if _, ok := ds["apply_patch_tool_type"]; ok {
		t.Errorf("an unknown model has the apply_patch tool, which Codex's fallback hasn't")
	}

	// A group: its smallest member's window, the efforts all take.
	auto := es["group/auto"]
	if auto["context_window"] != float64(Unknown) || len(efforts(auto)) != 0 || auto["base_instructions"] != Prompt {
		t.Errorf("auto (one member unknown): %v", auto)
	}
	best := es["group/best"]
	if auto["supports_search_tool"] != true {
		t.Errorf("auto: no tool search")
	}
	if best["context_window"] != float64(200000) || !slices.Equal(efforts(best), []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("best: window %v efforts %v", best["context_window"], efforts(best))
	}
	if none := es["group/none"]; none["context_window"] != float64(Unknown) {
		t.Errorf("empty group: %v", none["context_window"])
	}

	// Groups come first.
	var c struct {
		Models []map[string]any `json:"models"`
	}
	_ = json.Unmarshal(Catalog(ms, own(t)), &c)
	if s := c.Models[0]["slug"]; s != "group/auto" {
		t.Errorf("first entry %v", s)
	}
}

// TestCodexAcceptsCatalog hands the installed Codex the catalog, with its
// own built-in entries, and has it list the models back: a catalog Codex
// refuses fails it at start. Skipped where Codex is not installed.
func TestCodexAcceptsCatalog(t *testing.T) {
	bin, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("codex not installed")
	}
	home := t.TempDir() // no models_cache.json: Codex's built-in catalog
	o := ReadOwn(bin, home)
	if len(o) == 0 {
		t.Skip("this codex has no `debug models --bundled`")
	}
	var mine string
	for s := range o {
		mine = s
		break
	}
	ms := []Model{
		{ID: "group/auto", Members: []string{"codex/" + mine, "claude/claude-opus-5-5"}},
		{ID: "codex/" + mine},
		{ID: "claude/claude-opus-5-5", Window: 1000000, Efforts: []string{"low", "medium", "high", "xhigh", "max"}},
	}
	path := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(path, Catalog(ms, o), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "debug", "models", "-c", "model_catalog_json="+strings.ReplaceAll(`"`+path+`"`, `\`, `\\`))
	cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("codex refused the catalog: %v\n%s", err, out)
	}
	es := entries(t, out)
	want, _ := num(o[mine]["context_window"])
	for slug, window := range map[string]int{"group/auto": min(want, 1000000), mine: want, "claude/claude-opus-5-5": 1000000} {
		e, ok := es[slug]
		if !ok {
			t.Errorf("codex lists no %s: %s", slug, out)
			continue
		}
		if w, _ := num(e["context_window"]); w != window {
			t.Errorf("%s: window %d, want %d", slug, w, window)
		}
	}
}
