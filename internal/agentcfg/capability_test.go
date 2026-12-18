package agentcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// One id a program: every other name of it comes to its row.
func TestCanonicalID(t *testing.T) {
	for in, want := range map[string]string{"agy": "antigravity", "antigravity-cli": "antigravity", "antigravity": "antigravity",
		"claude": "claude", "cc": "cc", "mine": "mine"} {
		if got := CanonicalID(in); got != want {
			t.Errorf("CanonicalID(%q) = %q, want %q", in, got, want)
		}
	}
	for _, name := range []string{"agy", "antigravity", "antigravity-cli", "cc", "claude-code", "qwen-code", "factory"} {
		if Find(name) == nil {
			t.Errorf("Find(%q): none", name)
		}
	}
	if a := Find("agy"); a == nil || a.ID != "antigravity" {
		t.Errorf("Find(agy) = %+v", a)
	}
	ids := map[string]bool{}
	for _, a := range Agents {
		if ids[a.ID] || CanonicalID(a.ID) != a.ID {
			t.Errorf("catalog id %q is listed twice or is an alias", a.ID)
		}
		ids[a.ID] = true
	}
	for _, c := range Capabilities {
		if !ids[c.ID] {
			t.Errorf("capability row %q has no program in the catalog", c.ID)
		}
	}
}

// What the layers above ask of the table.
func TestCapabilityAnswers(t *testing.T) {
	for _, c := range []struct {
		program, model string
		ref            bool
	}{
		{"claude", "codex/gpt-6-luna", true}, {"claude", "group/auto", true}, {"claude", "opus", false},
		{"codex", "claude/claude-opus-5-5", true}, {"codex", "gpt-6-luna", false},
		// Programs that name their own models keep theirs, slash or not.
		{"opencode", "anthropic/claude-opus-5-5", false}, {"mine", "a/b", false},
	} {
		if got := PoolRef(c.program, c.model); got != c.ref {
			t.Errorf("PoolRef(%q, %q) = %v", c.program, c.model, got)
		}
	}
	for program, want := range map[string]bool{"claude": true, "codex": true, "antigravity": false, "kimi": false} {
		if got := SwitchesInPlace(program); got != want {
			t.Errorf("SwitchesInPlace(%q) = %v", program, got)
		}
	}
	if !LaunchWired("claude") || !LaunchWired("codex") || LaunchWired("kimi") {
		t.Error("LaunchWired: Claude Code and Codex are given the gateway at launch, Kimi through its config")
	}
	env := GatewayEnvFor("claude", "http://gw", "s1", "")
	if env["ANTHROPIC_BASE_URL"] != "http://gw" || env["ANTHROPIC_CUSTOM_HEADERS"] != "x-paddock-session: s1" {
		t.Errorf("claude gateway env: %v", env)
	}
	if env := GatewayEnvFor("codex", "http://gw", "s1", ""); env["PADDOCK_CODEX_BASE_URL"] != "http://gw/s/s1/v1" {
		t.Errorf("codex gateway env: %v", env)
	}
	// Antigravity CLI names only its own models, so a pool session's
	// model rides in the base URL it is started with.
	if !PoolRef("agy", "claude/claude-opus-5-5") || PoolRef("antigravity", "gemini-3-pro") || !LaunchWired("agy") {
		t.Error("antigravity: pool refs run through the gateway it is given at launch")
	}
	if got := RoutePath("agy", "paddock/group/auto"); got != "/as/group/auto" {
		t.Errorf("RoutePath = %q", got)
	}
	if RoutePath("antigravity", "gemini-3-pro") != "" || RoutePath("claude", "codex/gpt-6-luna") != "" {
		t.Error("RoutePath: only a pool model of a program that cannot be told it")
	}
	agy := GatewayEnvFor("agy", "http://gw", "s1", "codex/gpt-6-luna")
	if agy["GOOGLE_GEMINI_BASE_URL"] != "http://gw/s/s1/as/codex/gpt-6-luna" || agy["GEMINI_API_KEY"] == "" || strings.Contains(agy["GEMINI_API_KEY"], "{") {
		t.Errorf("antigravity gateway env: %v", agy)
	}
	if own := GatewayEnvFor("agy", "http://gw", "s1", ""); own["GOOGLE_GEMINI_BASE_URL"] != "http://gw/s/s1" {
		t.Errorf("antigravity gateway env, its own model: %v", own)
	}
	if c := Cap("agy"); c.GatewayAuth != "gemini-api-key" || !slices.Contains(c.GatewayArgs, "--settings") {
		t.Errorf("antigravity: %+v", c)
	}
	// The approvals matrix covers three programs; the rest say so.
	for _, id := range []string{"claude", "codex", "antigravity", "agy"} {
		if Experimental(id) {
			t.Errorf("%s is covered by the approvals matrix", id)
		}
	}
	for _, id := range []string{"gemini", "qwen", "kimi", "copilot", "droid", "opencode", "cursor", "mine"} {
		if !Experimental(id) {
			t.Errorf("%s is experimental", id)
		}
	}
	vars := GatewayVars()
	for _, v := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "OPENAI_BASE_URL", "CODEX_CONFIG", "PADDOCK_CODEX_BASE_URL",
		"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"} {
		if !slices.Contains(vars, v) {
			t.Errorf("GatewayVars lacks %s", v)
		}
	}
	// A program without a row: its own models, wired through its config
	// when the catalog knows how.
	if c := Cap("opencode"); c.PoolModels || c.Via != ViaConfig || c.Switch != SwitchHandoff {
		t.Errorf("opencode: %+v", c)
	}
	if c := Cap("cursor"); c.Via != "" {
		t.Errorf("cursor has no wiring: %+v", c)
	}
	// The row goes out as JSON (`paddock agents --json`).
	if _, err := json.Marshal(Cap("claude")); err != nil {
		t.Error(err)
	}
}

// `paddock env` prints from the table.
func TestShellLines(t *testing.T) {
	lines, ok := ShellLines("cc", "http://gw", "group/x")
	if !ok || !slices.Contains(lines, "export ANTHROPIC_BASE_URL=http://gw") || !slices.Contains(lines, "export ANTHROPIC_MODEL=group/x") {
		t.Errorf("claude: %v", lines)
	}
	lines, ok = ShellLines("agy", "http://gw", "")
	if !ok || !slices.Contains(lines, "export GOOGLE_GEMINI_BASE_URL=http://gw") || !slices.Contains(lines, "export GEMINI_API_KEY=paddock") {
		t.Errorf("antigravity: %v", lines)
	}
	if _, ok := ShellLines("qwen", "http://gw", ""); ok {
		t.Error("qwen reads only its config")
	}
}

// A wiring made under the program's older id is found, and put back,
// where it was written.
func TestLegacyAgentDir(t *testing.T) {
	e := Env{Paddock: t.TempDir()}
	if got := e.dir("antigravity"); filepath.Base(got) != "antigravity" {
		t.Errorf("new wiring goes to %s", got)
	}
	old := filepath.Join(e.Paddock, "agents", "agy")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "manifest.json"), []byte(`{"agent":"agy"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LoadManifest(e, Find("agy").ID)
	if err != nil || m == nil || m.Agent != "agy" {
		t.Fatalf("manifest under the older id: %+v %v", m, err)
	}
}

// Claude Code and Codex always go through the pool; Antigravity, started
// the same way, runs on its own sign-in unless put on the pool (0.0.23).
func TestAlwaysPool(t *testing.T) {
	if !AlwaysPool("claude") || !AlwaysPool("codex") || AlwaysPool("antigravity") || AlwaysPool("agy") || AlwaysPool("kimi") {
		t.Fatal("AlwaysPool: claude and codex only")
	}
}
