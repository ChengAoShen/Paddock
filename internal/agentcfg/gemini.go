package agentcfg

import "path/filepath"

var geminiAgent = &Agent{
	ID: "gemini", Name: "Gemini CLI (legacy)", Icon: "geminicli", Bin: "gemini",
	Docs: "https://geminicli.com/docs/", ACP: []string{"gemini", "--acp", "--approval-mode", "default"}, ACPBuiltin: true,
	// Orca (2026-12): asks before changes (default approval mode), never
	// opens a browser to sign in from a conversation
	MinVersion: "0.68.0", ACPEnv: map[string]string{"NO_BROWSER": "true"},
	TUI: &TUI{Command: "gemini", Resume: []string{"--resume", "{session}"}, Model: []string{"--model", "{model}"}},
	Install: []Installer{
		{Via: "npm", Cmd: "npm install -g @google/gemini-cli"},
		{Via: "brew", OS: unix, Cmd: "brew install gemini-cli"},
	},
	Note: "legacy: Google moved Gemini CLI users to Antigravity CLI (agy) on 2026-06-18; experimental: its approvals are not run end to end through the gateway",
	Files: func(e Env) Files {
		d := e.home(".gemini")
		cfg := filepath.Join(d, "settings.json")
		return Files{Config: cfg, Instructions: filepath.Join(d, "GEMINI.md"),
			MCP: cfg, MCPFormat: "gemini", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
	},
}

// ---- Gemini CLI: settings.json + ~/.gemini/.env ----

func wireGemini(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	env, err := w.Doc(filepath.Join(filepath.Dir(w.files.Config), ".env"))
	if err != nil {
		return err
	}
	if err := env.Set(w.Base, "GOOGLE_GEMINI_BASE_URL"); err != nil {
		return err
	}
	if err := env.Set(w.Key, "GEMINI_API_KEY"); err != nil {
		return err
	}
	if err := d.Set("gemini-api-key", "security", "auth", "selectedType"); err != nil {
		return err
	}
	return d.Set(w.Model, "model", "name")
}

func stateGemini(e Env, base string) State {
	cfg := Find("gemini").Files(e).Config
	s := State{Model: str(read(cfg), "model", "name")}
	s.Gateway = atBase(str(read(filepath.Join(filepath.Dir(cfg), ".env")), "GOOGLE_GEMINI_BASE_URL"), base)
	return s
}
