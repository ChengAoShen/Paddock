package agentcfg

import "path/filepath"

var codewhaleAgent = &Agent{
	ID: "codewhale", Name: "Codewhale", Icon: "deepseek", Bin: "codewhale",
	// Codewhale 0.10.4 (2026-12-09): the library's MCP servers through
	// its own mcp.json; skills did not reach its requests
	Can:  &Can{Verified: "0.10.4", Sessions: true, Approvals: true, LibraryMCP: true},
	Docs: "https://github.com/codewhale-hq/Codewhale", ACP: []string{"codewhale", "serve", "--acp"}, ACPBuiltin: true,
	// codewhale serve --acp answers session/new with an error when
	// mcpServers is not empty (0.1.x)
	NoMCP: true,
	Install: []Installer{
		{Via: "npm", Cmd: "npm install -g codewhale"},
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://codewhale.net/install.sh | sh"},
		{Via: "winget", OS: []string{"windows"}, Cmd: "winget install --id HunterBown.CodeWhale --exact --source winget"},
		{Via: "scoop", OS: []string{"windows"}, Cmd: "scoop install codewhale"},
	},
	Files: func(e Env) Files {
		d := e.dirEnv("CODEWHALE_HOME", ".codewhale")
		return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"),
			MCP: filepath.Join(d, "mcp.json"), MCPFormat: "plain", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
	},
}

// ---- Codewhale: config.toml named provider ----

func wireCodewhale(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	for _, kv := range [][2]string{{"provider", ours}, {"default_text_model", w.Model}} {
		if err := d.Set(kv[1], kv[0]); err != nil {
			return err
		}
	}
	for _, kv := range [][2]string{{"kind", "openai-compatible"}, {"base_url", w.v1()}, {"api_key", w.Key},
		{"model", w.Model}, {"wire", "responses"}} {
		if err := d.Set(kv[1], "providers", ours, kv[0]); err != nil {
			return err
		}
	}
	// the window per model (128K without it, unless a catalog knows the
	// model); verified with Codewhale 0.10.4, docs/CONFIGURATION.md "Custom
	// OpenAI-Compatible Gateways": `/context json` shows it as configured
	return d.Set(map[string]any{w.Model: w.window()}, "providers", ours, "model_context_windows")
}

func stateCodewhale(e Env, base string) State {
	d := read(Find("codewhale").Files(e).Config)
	p := str(d, "provider")
	return State{Model: str(d, "default_text_model"), Gateway: p != "" && atBase(str(d, "providers", p, "base_url"), base)}
}
