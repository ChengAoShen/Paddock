package agentcfg

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"paddock/internal/modelinfo"
)

var claudeAgent = &Agent{
	ID: "claude", Name: "Claude Code", Icon: "claudecode", Bin: "claude",
	// Claude Code 2.1.340 through Paddock's driver (2026-12-09)
	Can:  &Can{Verified: "2.1.340", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs: "https://code.claude.com/docs/en/setup", ToolsChanged: true,
	// Its conversations run through Paddock's own driver of its
	// stream-json (internal/native/claude), the only way (docs/AGENTS.md).
	Native: "claude",
	// claude --resume <id> continues the same session id (unless
	// --fork-session); --session-id starts one with an id we pick.
	TUI: &TUI{Command: "claude", Resume: []string{"--resume", "{session}"}, New: []string{"--session-id", "{session}"},
		Model: []string{"--model", "{model}"}},
	Modes: &ModeMap{Ask: []string{"default"}, Edit: []string{"acceptEdits"}, Plan: []string{"plan"}, Bypass: []string{"bypassPermissions"},
		// Claude Code's own auto mode (offered for some models and plans).
		Auto: []string{"auto"},
		// Direct, the program runs its own modes (docs/权限与通讯.md).
		OwnModes: true},
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://claude.ai/install.sh | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://claude.ai/install.ps1 | iex"},
		{Via: "brew", OS: unix, Cmd: "brew install --cask claude-code"},
		{Via: "winget", OS: []string{"windows"}, Cmd: "winget install Anthropic.ClaudeCode"},
		{Via: "npm", Cmd: "npm install -g @anthropic-ai/claude-code"},
	},
	Note: "goes through the gateway like every agent, its own Claude sign-in passed through; --direct puts it back on api.anthropic.com",
	Files: func(e Env) Files {
		d := e.dirEnv("CLAUDE_CONFIG_DIR", ".claude")
		mcp := e.home(".claude.json")
		if v := e.env("CLAUDE_CONFIG_DIR"); v != "" {
			mcp = filepath.Join(v, ".claude.json")
		}
		return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "CLAUDE.md"),
			MCP: mcp, MCPFormat: "claude", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
	},
}

// ---- Claude Code: settings.json "env" ----

var claudeModelEnv = []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"}

// Claude Code goes through Paddock's gateway like every other agent (as in
// magpie): a Claude model keeps its own sign-in, passed through, and a
// gateway ref (provider/model) is served from the pool. Remote control is
// Paddock's own; `--direct` (Gateway false) puts it back on
// api.anthropic.com for anyone who wants Claude's built-in Remote Control.
func wireClaude(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	ref := isRef(w.Model)
	dropModels := func() error {
		for _, k := range claudeModelEnv {
			if err := d.Delete("env", k); err != nil {
				return err
			}
		}
		return nil
	}
	if !w.Gateway {
		if ref {
			return fmt.Errorf("%q is a gateway model: drop --direct to route Claude Code through Paddock", w.Model)
		}
		if atBase(str(d, "env", "ANTHROPIC_BASE_URL"), w.Base) {
			for _, k := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"} {
				if err := d.Delete("env", k); err != nil {
					return err
				}
			}
			if err := dropModels(); err != nil {
				return err
			}
		}
		return d.Set(w.Model, "model")
	}
	if err := d.Set(w.Base, "env", "ANTHROPIC_BASE_URL"); err != nil {
		return err
	}
	if !ref {
		if str(d, "env", "ANTHROPIC_AUTH_TOKEN") == w.Key {
			if err := d.Delete("env", "ANTHROPIC_AUTH_TOKEN"); err != nil {
				return err
			}
		}
		if err := dropModels(); err != nil {
			return err
		}
		return d.Set(w.Model, "model")
	}
	if err := d.Set(w.Key, "env", "ANTHROPIC_AUTH_TOKEN"); err != nil {
		return err
	}
	for _, k := range claudeModelEnv {
		if err := d.Set(w.Model, "env", k); err != nil {
			return err
		}
	}
	// the window Claude Code takes a model it does not know for (below);
	// a Claude model it knows by its name
	if !modelinfo.ClaudeNamed(w.Model) {
		return d.Set(strconv.Itoa(w.window()), "env", claudeContextEnv)
	}
	return nil
}

func stateClaude(e Env, base string) State {
	d := read(Find("claude").Files(e).Config)
	if d == nil {
		return State{}
	}
	s := State{Model: str(d, "model"), Gateway: atBase(str(d, "env", "ANTHROPIC_BASE_URL"), base)}
	if m := str(d, "env", "ANTHROPIC_MODEL"); m != "" {
		s.Model = m
	}
	return s
}

// What a pool session of Claude Code is told of the pool's models, from
// the facts the gateway lists (modelinfo). Codex's model catalog is
// codexcat's; the programs wired through their own config files take the
// facts of the one model they are wired to (their wirings, Target.Info).

// Claude Code knows the windows of Anthropic's models by their names.
// Any other model it is handed (codex/gpt-6-luna, group/auto) it takes
// for a window of CLAUDE_CODE_MAX_CONTEXT_TOKENS, 200K without it, one
// value for every such model; since 2.1.340 it holds a conversation to
// that window itself ("Claude Code doesn't recognize the model …, so it
// assumes a context window of …; set CLAUDE_CODE_MAX_CONTEXT_TOKENS to its
// real window", its own message). Each model's auto-compact window it
// takes from modelSettings.<id>.autoCompactWindow, the id as it was handed
// it, lowercased, a number from 100000 to 1000000 (Magpie's reading of
// 2.1.296–2.1.316, claude_budget.go). So a pool session is told the
// largest window of the pool's other models, and each model below what
// Claude Code would take it for compacts at its own.
const (
	claudeContextEnv = "CLAUDE_CODE_MAX_CONTEXT_TOKENS"
	claudeCompactMin = 100000
	claudeCompactMax = 1000000
)

// ClaudeFacts are the settings that tell a pool session of Claude Code on
// model the windows of the pool's models (list, as the gateway lists
// them). An auto-compact window below 100K cannot be told: a session
// started on such a model is told its window as the one of every model
// (so it compacts in time, and any other model early); a model below 100K
// switched to later compacts at 100K.
func ClaudeFacts(list []modelinfo.Listed, model string) Overrides {
	top := 0
	for _, l := range list {
		if !modelinfo.ClaudeNamed(l.ID) {
			top = max(top, l.Info().WindowOr())
		}
	}
	top = min(top, claudeCompactMax)
	if in, ok := modelinfo.Find(list, model); ok && !modelinfo.ClaudeNamed(model) && in.WindowOr() < claudeCompactMin {
		top = in.WindowOr()
	}
	per := map[string]any{}
	for _, l := range list {
		assumed := top
		if modelinfo.ClaudeNamed(l.ID) {
			if l.Window <= 0 {
				continue // Claude Code knows it
			}
			assumed = modelinfo.Of("claude", l.ID).Window
		}
		id := strings.ToLower(strings.TrimSuffix(l.ID, "[1m]"))
		if w := l.Info().WindowOr(); w < assumed {
			per[id] = map[string]any{"autoCompactWindow": clamp(w, claudeCompactMin, claudeCompactMax)}
		}
	}
	var o Overrides
	if top > 0 {
		o.ClaudeEnv = map[string]string{claudeContextEnv: strconv.Itoa(top)}
	}
	if len(per) > 0 {
		o.ClaudeSettings = map[string]any{"modelSettings": per}
	}
	return o
}
