package agentcfg

import "path/filepath"

var grokAgent = &Agent{
	ID: "grok", Name: "Grok Build", Icon: "grok", Bin: "grok",
	Docs: "https://x.ai/cli", ACP: []string{"grok", "agent", "stdio"}, ACPBuiltin: true,
	// From Orca's launch spec (2026-12), not run here: --always-approve
	// only for a conversation in bypass, before stdio.
	BypassArgs: []string{"--always-approve"}, BypassAt: 2,
	AuthPrefer: []AuthPref{{Method: "xai.api_key", IfEnv: "XAI_API_KEY"}, {Method: "cached_token"}},
	Install:    []Installer{{Via: "npm", Cmd: "npm install -g @xai-official/grok"}},
	Files: func(e Env) Files {
		d := e.dirEnv("GROK_HOME", ".grok")
		return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
}
