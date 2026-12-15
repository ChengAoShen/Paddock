package agentcfg

var auggieAgent = &Agent{
	ID: "auggie", Name: "Auggie (Augment)", Icon: "augment", Bin: "auggie",
	Docs: "https://docs.augmentcode.com/cli", ACP: []string{"auggie", "--acp"}, ACPBuiltin: true,
	MinVersion: "1.2.0", // Orca (2026-12)
	Install:    []Installer{{Via: "npm", Cmd: "npm install -g @augmentcode/auggie"}},
	Note:       "runs on Augment's own models and sign-in",
	Files: func(e Env) Files {
		return Files{Config: e.home(".augment", "settings.json")}
	},
}
