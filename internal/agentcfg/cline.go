package agentcfg

import "path/filepath"

var clineAgent = &Agent{
	ID: "cline", Name: "Cline CLI", Icon: "cline", Bin: "cline",
	Docs: "https://docs.cline.bot/cline-cli", ACP: []string{"cline", "--acp"}, ACPBuiltin: true,
	// Orca (2026-12): its conversations kept locally, not by a daemon
	MinVersion: "3.0.66", ACPEnv: map[string]string{"CLINE_SESSION_BACKEND_MODE": "local"},
	Install: []Installer{{Via: "npm", Cmd: "npm install -g cline"}},
	Note:    "wire by hand: its openai-compatible provider, base URL http://127.0.0.1:3535/v1, key paddock",
	Files: func(e Env) Files {
		d := e.dirEnv("CLINE_DIR", ".cline")
		return Files{Config: filepath.Join(d, "data", "settings", "providers.json"), Skills: filepath.Join(d, "skills")}
	},
}
