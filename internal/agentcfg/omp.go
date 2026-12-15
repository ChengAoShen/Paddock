package agentcfg

import "path/filepath"

// Oh My Pi (omp), a Pi fork that serves ACP itself. Launch spec from
// Orca's acp-launch-registry.ts (2026-12); not run here (unverified).
var ompAgent = &Agent{
	ID: "omp", Name: "Oh My Pi", Icon: "omp", Bin: "omp",
	Docs: "https://github.com/can1357/oh-my-pi", ACP: []string{"omp", "acp"}, ACPBuiltin: true,
	MinVersion: "17.0.5",
	// answering forms marks the session as having a screen, and a bash
	// with a pty would then open an overlay ACP cannot draw
	ACPEnv: map[string]string{"PI_NO_PTY": "1"},
	// instructions go in a file added to its system prompt, named in
	// the same argument
	PromptFileArg: "--append-system-prompt=",
	Install:       []Installer{{Via: "npm", Cmd: "npm install -g @oh-my-pi/pi-coding-agent"}},
	Files: func(e Env) Files {
		d := e.dirEnv("PI_CODING_AGENT_DIR", ".omp", "agent")
		return Files{Config: filepath.Join(d, "config.yml"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
}
