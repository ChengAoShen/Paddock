package agentcfg

import (
	"path/filepath"
	"strings"

	"paddock/internal/agentcfg/edit"
)

var opencodeAgent = &Agent{
	ID: "opencode", Name: "OpenCode", Icon: "opencode", Bin: "opencode",
	// OpenCode 2.4.6 (2026-12-09): it asks, with diffs, when its session
	// is told permission "ask" (agentcfg.Apply, OPENCODE_CONFIG_CONTENT)
	Can:  &Can{Verified: "2.4.6", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs: "https://opencode.ai/docs", ACP: []string{"opencode", "acp"}, ACPBuiltin: true, LazyTools: true,
	TUI: &TUI{Command: "opencode", Resume: []string{"--session", "{session}"}},
	Install: []Installer{
		{Via: "npm", Cmd: "npm install -g @opencode/cli"},
		{Via: "brew", OS: unix, Cmd: "brew install opencode"},
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://opencode.ai/v2/install | bash"},
	},
	Files: func(e Env) Files {
		d := e.xdg("opencode")
		cfg := filepath.Join(d, "opencode.json")
		if c := filepath.Join(d, "opencode.jsonc"); !exists(cfg) && exists(c) {
			cfg = c
		}
		return Files{Config: cfg, Instructions: filepath.Join(d, "AGENTS.md"),
			MCP: cfg, MCPFormat: "opencode", MCPKey: []string{"mcp", "servers"},
			Skills: filepath.Join(d, "skills"), SkillsAlso: "claude"}
	},
}

// ---- OpenCode: a provider of its own; OpenCode 2 renamed the keys ----

func wireOpenCode(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	v2 := OpenCodeV2(w.Version, d)
	models := map[string]any{w.Model: openCodeModel(w, v2)}
	for _, o := range w.others() {
		models[o.Model] = openCodeModel(o, v2)
	}
	if v2 {
		err = d.Set(map[string]any{"name": "Paddock", "package": "@opencode/ai/providers/openai-compatible",
			"settings": map[string]any{"baseURL": w.v1(), "apiKey": w.Key}, "models": models}, "providers", ours)
	} else {
		err = d.Set(map[string]any{"name": "Paddock", "npm": "@ai-sdk/openai-compatible",
			"options": map[string]any{"baseURL": w.v1(), "apiKey": w.Key}, "models": models}, "provider", ours)
	}
	if err != nil {
		return err
	}
	return d.Set(ours+"/"+w.Model, "model")
}

// openCodeModel is one model of OpenCode's paddock provider.
func openCodeModel(w *Wiring, v2 bool) map[string]any {
	// limit: the window and the reply limit, which OpenCode compacts by
	m := map[string]any{"name": w.Model, "limit": map[string]any{"context": w.window(), "output": w.Info.MaxOutput}}
	if v2 {
		// 2.x (verified with 2.4.6, packages/schema/src/config/provider.ts):
		// no output limit falls back to its own 32K; the input kinds and
		// reasoning are capabilities, and "modalities" / "reasoning" are
		// dropped without a word. Without reasoning it takes every model
		// to reason and sends an effort, so one is declared only when the
		// efforts are known.
		if w.Info.MaxOutput <= 0 {
			m["limit"] = map[string]any{"context": w.window()}
		}
		c := map[string]any{"input": w.inputs(), "output": []string{"text"}}
		if w.reasons() {
			c["reasoning"] = map[string]any{"supported": true, "effort": w.Info.Efforts}
		}
		m["capabilities"] = c
	} else {
		// 1.x (verified with opencode-ai 1.19.6): modalities, reasoning
		if w.Info.Images {
			m["modalities"] = map[string]any{"input": w.inputs(), "output": []string{"text"}}
		}
		if w.reasons() {
			m["reasoning"] = true
		}
	}
	return m
}

// OpenCodeV2 says whether the installed OpenCode is 2.x; with no binary to
// ask, a config already in 1.x's words ("provider") is 1.x.
func OpenCodeV2(version string, d edit.Doc) bool {
	if m := major(version); m >= 0 {
		return m >= 2
	}
	return !d.Has("provider")
}

func stateOpenCode(e Env, base string) State {
	m := str(read(Find("opencode").Files(e).Config), "model")
	rest, ok := strings.CutPrefix(m, ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok}
}
