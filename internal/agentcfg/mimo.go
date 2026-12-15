package agentcfg

import "path/filepath"

// Xiaomi's MiMo Code, an OpenCode fork under MIMOCODE_* names; sign-in
// and conversations live in <XDG_DATA_HOME>/mimocode. Launch spec from
// Orca's mimo-acp-launch-spec.ts (2026-12); not run here (unverified).
var mimoAgent = &Agent{
	ID: "mimo", Name: "MiMo Code", Icon: "xiaomimimo", Bin: "mimo",
	Docs: "https://mimo.xiaomi.com", ACP: []string{"mimo", "acp"}, ACPBuiltin: true,
	// its ACP cannot answer the question tool
	ACPEnv: map[string]string{"MIMOCODE_ENABLE_QUESTION_TOOL": "false"},
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://mimo.xiaomi.com/install | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://mimo.xiaomi.com/install.ps1 | iex"},
		{Via: "npm", Cmd: "npm install -g @mimo-ai/cli"},
	},
	Files: func(e Env) Files {
		d := e.home(".config", "mimocode")
		return Files{Config: filepath.Join(d, "mimocode.json"), Instructions: filepath.Join(d, "AGENTS.md")}
	},
}
