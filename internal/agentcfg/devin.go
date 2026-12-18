package agentcfg

import (
	"path/filepath"
	"runtime"
)

// Devin's CLI. Launch spec from Orca's devin-acp-launch-spec.ts (2026-12);
// not run here (unverified in docs/AGENTS.md).
var devinAgent = &Agent{
	ID: "devin", Name: "Devin", Icon: "devin", Bin: "devin",
	// in-process: a Devin daemon would own the session and keep the
	// environment of the conversation that started it
	Docs: "https://docs.devin.ai/cli", ACP: []string{"devin", "acp", "--process-model", "in-process"}, ACPBuiltin: true,
	SignIn:     "a Devin account (run devin auth login)",
	MinVersion: "3000.14.30821",
	// Devin enforces its own modes; its ask is read-only, the nearest it
	// has to asking before edits.
	Modes: &ModeMap{Ask: []string{"ask"}, Edit: []string{"accept-edits"}, Auto: []string{"smart"}, Bypass: []string{"bypass"}, OwnModes: true, AskReadOnly: true},
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://cli.devin.ai/install.sh | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://cli.devin.ai/install.ps1 | iex"},
	},
	Files: func(e Env) Files {
		d := filepath.Join(xdgData(e), "devin")
		return Files{Config: filepath.Join(d, "config.json"), Instructions: filepath.Join(d, "AGENTS.md")}
	},
}

// xdgData is XDG_DATA_HOME, or its default (%APPDATA% on Windows).
func xdgData(e Env) string {
	if v := e.env("XDG_DATA_HOME"); v != "" {
		return v
	}
	goos := e.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos == "windows" {
		if v := e.env("APPDATA"); v != "" {
			return v
		}
		return e.home("AppData", "Roaming")
	}
	return e.home(".local", "share")
}
