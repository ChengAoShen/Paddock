package agentcfg

var kiroAgent = &Agent{
	ID: "kiro", Name: "Kiro CLI", Icon: "kiro", Bin: "kiro-cli",
	Docs: "https://kiro.dev/docs/cli", ACP: []string{"kiro-cli", "acp"}, ACPNative: true,
	Install: []Installer{{Via: "script", OS: unix, Cmd: "curl -fsSL https://cli.kiro.dev/install | bash"}},
	Note:    "runs on Kiro's own models and sign-in",
	Files: func(e Env) Files {
		return Files{Instructions: e.home(".kiro", "steering", "AGENTS.md")}
	},
}
