package agentcfg

import "path/filepath"

var vibeAgent = &Agent{
	ID: "vibe", Name: "Mistral Vibe", Icon: "mistral", Bin: "vibe",
	Docs: "https://docs.mistral.ai/vibe", ACP: []string{"vibe-acp"}, ACPBuiltin: true,
	Install: []Installer{{Via: "script", Cmd: "uv tool install mistral-vibe"}, {Via: "script", OS: unix, Cmd: "curl -LsSf https://mistral.ai/vibe/install.sh | bash"}},
	Files: func(e Env) Files {
		d := e.dirEnv("VIBE_HOME", ".vibe")
		return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
}
