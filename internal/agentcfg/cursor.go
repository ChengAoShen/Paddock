package agentcfg

var cursorAgent = &Agent{
	ID: "cursor", Name: "Cursor CLI", Icon: "cursor", Bin: "cursor-agent",
	Docs: "https://cursor.com/docs/cli", ACP: []string{"cursor-agent", "--disable-auto-update", "acp"}, ACPBuiltin: true,
	// Orca (2026-12): auto update off; 2.x builds from 2.0.13, the older
	// dated builds from 2026.10.21
	MinVersion: "2.0.13,2026.10.21",
	Install:    []Installer{{Via: "script", OS: unix, Cmd: "curl https://cursor.com/install -fsS | bash"}},
	Note:       "runs on Cursor's own models and sign-in",
	Files: func(e Env) Files {
		// its MCP servers are Cursor's ~/.cursor/mcp.json, which the library reads as the editor's
		return Files{Config: e.home(".cursor", "cli-config.json")}
	},
}
