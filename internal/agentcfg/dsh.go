package agentcfg

import "path/filepath"

var dshAgent = &Agent{
	// DeepSeek's own harness; its config is a YAML patch list Paddock
	// doesn't edit yet, so it is wired from its Models page
	ID: "dsh", Name: "DeepSeek Harness", Icon: "deepseek", Bin: "dsh",
	Docs: "https://github.com/deepseek-ai/deepseek-harness", ACP: []string{"dsh", "acp"}, ACPBuiltin: true,
	// Orca (2026-12): MCP commands by absolute path
	MinVersion: "0.2.0", AbsMCP: true,
	Install: []Installer{{Via: "npm", Cmd: "npm install -g @deepseek-ai/dsh"}},
	Note:    "wire by hand: Models page > Add model provider, OpenAI Chat, base URL http://127.0.0.1:3535/v1, key paddock",
	Files: func(e Env) Files {
		d := e.dirEnv("DSH_HOME", ".dsh")
		return Files{Config: filepath.Join(d, "profiles", "default", "cordis.patch.yml"),
			Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
}
