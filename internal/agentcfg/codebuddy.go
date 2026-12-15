package agentcfg

import "path/filepath"

var codebuddyAgent = &Agent{
	ID: "codebuddy", Name: "CodeBuddy Code", Icon: "codebuddy", Bin: "codebuddy",
	Docs: "https://www.codebuddy.ai/docs/cli", ACP: []string{"codebuddy", "--acp"}, ACPBuiltin: true,
	MinVersion: "2.121.0", // Orca (2026-12)
	// its permission modes (Orca, 2026-12)
	Modes:   &ModeMap{Ask: []string{"default"}, Edit: []string{"acceptEdits"}, Auto: []string{"auto"}, Bypass: []string{"fullAccess"}},
	Install: []Installer{{Via: "npm", Cmd: "npm install -g @tencent-ai/codebuddy-code"}},
	Files: func(e Env) Files {
		d := e.dirEnv("CODEBUDDY_CONFIG_DIR", ".codebuddy")
		return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "CODEBUDDY.md"), Skills: filepath.Join(d, "skills")}
	},
}
