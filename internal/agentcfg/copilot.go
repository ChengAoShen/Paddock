package agentcfg

import (
	"path/filepath"
	"strings"
)

var copilotAgent = &Agent{
	ID: "copilot", Name: "GitHub Copilot CLI", Icon: "githubcopilot", Bin: "copilot",
	// Copilot CLI 1.0.123 (2026-12-09)
	Can:  &Can{Verified: "1.0.123", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs: "https://docs.github.com/en/copilot/how-tos/copilot-cli", ACP: []string{"copilot", "--acp"}, ACPBuiltin: true, ToolsChanged: true,
	MinVersion: "1.0.88", // Orca (2026-12)
	Install: []Installer{
		{Via: "npm", Cmd: "npm install -g @github/copilot"},
		{Via: "brew", OS: unix, Cmd: "brew install --cask copilot-cli"},
		{Via: "winget", OS: []string{"windows"}, Cmd: "winget install GitHub.Copilot"},
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://gh.io/copilot-install | bash"},
	},
	Files: func(e Env) Files {
		d := e.dirEnv("COPILOT_HOME", ".copilot")
		return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "copilot-instructions.md"),
			MCP: filepath.Join(d, "mcp-config.json"), MCPFormat: "copilot", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
	},
}

// ---- Copilot CLI: providers.json (BYOK) + settings.json model ----

func copilotProviders(e Env, f Files) string {
	if p := e.env("COPILOT_PROVIDERS_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(filepath.Dir(f.Config), "providers.json")
}

func wireCopilot(w *Wiring) error {
	p, err := w.Doc(copilotProviders(w.Env, w.files))
	if err != nil {
		return err
	}
	provs := append(without(value(p, "providers"), "name", is(ours)),
		map[string]any{"name": ours, "type": "openai", "baseUrl": w.v1(), "apiKey": w.Key})
	models := append(without(value(p, "models"), "provider", is(ours)), copilotModel(w))
	for _, o := range w.others() {
		models = append(models, copilotModel(o))
	}
	if err := p.Set(provs, "providers"); err != nil {
		return err
	}
	if err := p.Set(models, "models"); err != nil {
		return err
	}
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	return d.Set(ours+"/"+w.Model, "model")
}

// copilotModel is one BYOK model of the paddock provider. BYOK's limits:
// the window, the prompt (the window less the reply) and the reply;
// capabilities.supports.vision its image input, and .reasoning_effort (a
// list) the efforts it offers. Verified with Copilot CLI 1.0.123 without a
// GitHub sign-in: the window it holds a conversation to is maxPromptTokens.
func copilotModel(w *Wiring) map[string]any {
	sup := map[string]any{"vision": w.Info.Images}
	if w.reasons() {
		sup["reasoning_effort"] = w.Info.Efforts
	}
	m := map[string]any{"id": w.Model, "provider": ours, "name": w.Model, "maxContextWindowTokens": w.window(),
		"maxPromptTokens": w.window(), "capabilities": map[string]any{"supports": sup}}
	if out := w.Info.MaxOutput; out > 0 {
		m["maxOutputTokens"] = out
		if out < w.window() {
			m["maxPromptTokens"] = w.window() - out
		}
	}
	return m
}

func stateCopilot(e Env, base string) State {
	m := str(read(Find("copilot").Files(e).Config), "model")
	rest, ok := strings.CutPrefix(m, ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok}
}
