package agentcfg

import "path/filepath"

var grokAgent = &Agent{
	ID: "grok", Name: "Grok Build", Icon: "grok", Bin: "grok",
	Docs: "https://x.ai/cli", ACP: []string{"grok", "agent", "stdio"}, ACPNative: true,
	Install: []Installer{{Via: "npm", Cmd: "npm install -g @xai-official/grok"}},
	Files: func(e Env) Files {
		d := e.dirEnv("GROK_HOME", ".grok")
		return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
}
