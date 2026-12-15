package agentcfg

import "path/filepath"

var codexAgent = &Agent{
	ID: "codex", Name: "Codex CLI", Icon: "codex", Bin: "codex",
	// Codex 0.172.0 through Paddock's driver (2026-12-09); diffs are
	// apply_patch's, which the fake model did not call
	Can:     &Can{Verified: "0.172.0", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs:    "https://developers.openai.com/codex",
	RunName: "Codex",
	// Its conversations run through Paddock's own driver of its
	// app-server (internal/native/codex), the only way (docs/AGENTS.md).
	// The session id is the Codex thread id: codex resume <id>.
	Native: "codex",
	TUI: &TUI{Command: "codex", Resume: []string{"resume", "{session}"}, Model: []string{"-m", "{model}"},
		// The built-in provider: openai_base_url moves no other.
		Gateway: []string{"-c", `openai_base_url="{gateway}/s/{paddock}/v1"`, "-c", `model_provider="openai"`}},
	// The driver's modes: read-only, auto (workspace-write), agent (auto
	// with Codex's reviewer agent) and full-access. Planning is Codex's
	// collaboration mode (a config option), on top of read-only. The
	// other ids are codex-acp's, which sessions made before 0.0.22
	// recorded: workspace-write, agent-full-access.
	Modes: &ModeMap{Ask: []string{"read-only"}, Edit: []string{"auto", "workspace-write"}, Plan: []string{"read-only"},
		Bypass:     []string{"full-access", "agent-full-access"},
		Auto:       []string{"agent"},
		PlanOption: &PlanOption{ID: "collaboration_mode", On: "plan", Off: "default"},
		OwnModes:   true},
	Install: []Installer{
		{Via: "npm", Cmd: "npm install -g @openai/codex"},
		{Via: "brew", OS: unix, Cmd: "brew install --cask codex"},
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://chatgpt.com/codex/install.sh | sh"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://chatgpt.com/codex/install.ps1 | iex"},
	},
	Files: func(e Env) Files {
		d := e.dirEnv("CODEX_HOME", ".codex")
		cfg := filepath.Join(d, "config.toml")
		return Files{Config: cfg, Instructions: filepath.Join(d, "AGENTS.md"),
			MCP: cfg, MCPFormat: "codex", MCPKey: []string{"mcp_servers"}, Skills: filepath.Join(d, "skills")}
	},
}

// ---- Codex: config.toml model_provider ----

func wireCodex(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	for _, kv := range [][2]string{{"model", w.Model}, {"model_provider", ours}} {
		if err := d.Set(kv[1], kv[0]); err != nil {
			return err
		}
	}
	// the window Codex compacts against, for a model its own catalog does
	// not have (a pool session gets a whole catalog instead: codexcat)
	if err := d.Set(w.window(), "model_context_window"); err != nil {
		return err
	}
	for _, kv := range [][2]string{{"name", "Paddock"}, {"base_url", w.v1()}, {"wire_api", "responses"},
		{"experimental_bearer_token", w.Key}} {
		if err := d.Set(kv[1], "model_providers", ours, kv[0]); err != nil {
			return err
		}
	}
	return nil
}

func stateCodex(e Env, base string) State {
	d := read(Find("codex").Files(e).Config)
	if d == nil {
		return State{}
	}
	p := str(d, "model_provider")
	return State{Model: str(d, "model"), Gateway: p != "" && atBase(str(d, "model_providers", p, "base_url"), base)}
}
