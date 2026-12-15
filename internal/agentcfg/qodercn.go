package agentcfg

import "path/filepath"

// Qoder CLI China (qoderclicn) is Qoder CLI's mainland build, with its own
// sign-in and home. Launch spec from Orca's qoder-cn-acp-launch-spec.ts
// (2026-12); not run here (unverified in docs/AGENTS.md). The
// international qodercli stays in its own window: its ACP only runs on
// Qoder's models after its own login, and Paddock has not seen it run.
var qodercnAgent = &Agent{
	ID: "qodercn", Name: "Qoder CLI (China)", Icon: "qoder", Bin: "qoderclicn",
	Docs: "https://qoder.com.cn/cli", ACP: []string{"qoderclicn", "--acp"}, ACPBuiltin: true,
	SignIn: "a Qoder China account (run qoderclicn and use /login)",
	// Its ACP refuses a stdio MCP server named by a bare command, and takes
	// instructions only as a file added to its system prompt.
	AbsMCP: true, PromptFileArg: "--append-system-prompt-file",
	// It lists its models only with --list-models: "Display Name (id)"
	// lines, or bare ids (ListModels).
	ListModels: []string{"qoderclicn", "--list-models"},
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://qoder.com.cn/install | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://qoder.com.cn/install.ps1 | iex"},
	},
	Files: func(e Env) Files {
		d := e.dirEnv("QODERCN_CONFIG_DIR", ".qoder-cn")
		return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
}
