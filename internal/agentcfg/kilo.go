package agentcfg

import "path/filepath"

// Kilo's CLI, an OpenCode fork under KILO_* names; sign-in and
// conversations live in <XDG_DATA_HOME>/kilo. Launch spec from Orca's
// kilo-acp-launch-spec.ts (2026-12); not run here (unverified).
var kiloAgent = &Agent{
	ID: "kilo", Name: "Kilo", Icon: "kilo", Bin: "kilo",
	Docs: "https://kilo.ai/docs/cli", ACP: []string{"kilo", "acp"}, ACPBuiltin: true,
	// its ACP cannot answer the question tool
	ACPEnv: map[string]string{"KILO_ENABLE_QUESTION_TOOL": "false"},
	// its build mode is code
	Modes: &ModeMap{Ask: []string{"code"}, Plan: []string{"plan"}},
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://kilo.ai/cli/install | bash"},
		{Via: "npm", Cmd: "npm install -g @kilocode/cli"},
	},
	Files: func(e Env) Files {
		d := e.home(".config", "kilo")
		return Files{Config: filepath.Join(d, "kilo.json"), Instructions: filepath.Join(d, "AGENTS.md")}
	},
}
