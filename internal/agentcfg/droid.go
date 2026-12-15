package agentcfg

import (
	"path/filepath"
	"strings"
)

var droidAgent = &Agent{
	ID: "droid", Name: "Factory Droid", Icon: "factory", Bin: "droid",
	Docs: "https://docs.factory.ai/cli", ACP: []string{"droid", "exec", "--output-format", "acp"}, ACPBuiltin: true,
	// droid exec asks for a Factory sign-in before anything, wired or not
	SignIn: "a Factory account (run droid once and sign in)",
	// From Orca's droid-acp-launch-spec.ts (2026-12), not run here: auto
	// update off (it would replace itself mid-conversation), its autonomy
	// levels as modes, session/resume over session/load (no replay), the
	// instructions in a file, and a failed command read from its output.
	MinVersion:  "0.236.0",
	ACPEnv:      map[string]string{"DROID_DISABLE_AUTO_UPDATE": "true", "FACTORY_DROID_AUTO_UPDATE_ENABLED": "false"},
	Modes:       &ModeMap{Ask: []string{"normal"}, Auto: []string{"auto-medium"}, Bypass: []string{"auto-high"}, OwnModes: true},
	ResumeFirst: true, PromptFileArg: "--append-system-prompt-file", ShellExit: true,
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://app.factory.ai/cli | sh"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://app.factory.ai/cli/windows | iex"},
		{Via: "brew", OS: unix, Cmd: "brew install --cask droid"},
		{Via: "npm", Cmd: "npm install -g droid"},
	},
	Files: func(e Env) Files {
		d := e.home(".factory")
		if v := e.env("FACTORY_HOME_OVERRIDE"); v != "" {
			d = filepath.Join(v, ".factory")
		}
		return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "AGENTS.md"),
			MCP: filepath.Join(d, "mcp.json"), MCPFormat: "claude", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
	},
}

// ---- Factory Droid: settings.json customModels ----

// droidTokens is the reply limit Droid is told for a model whose own is
// not known (what Paddock told it before it knew any).
const droidTokens = 16384

func wireDroid(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	id := "custom:" + ours + "/" + w.Model
	l := without(value(d, "customModels"), "id", func(s string) bool { return strings.HasPrefix(s, "custom:"+ours+"/") })
	m := map[string]any{"id": id, "model": w.Model, "displayName": "Paddock: " + w.Model, "baseUrl": w.v1(),
		"apiKey": w.Key, "provider": "generic-chat-completion-api", "maxContextLimit": w.window(),
		"maxOutputTokens": or(w.Info.MaxOutput, droidTokens), "noImageSupport": !w.Info.Images}
	// Droid gives a custom model without reasoningEffort no efforts at all
	// (verified with droid 1.30.0: with one it offers off…high and sends
	// reasoning_effort)
	if w.reasons() {
		m["reasoningEffort"] = middle(w.Info.Efforts)
	}
	l = append(l, m)
	if err := d.Set(l, "customModels"); err != nil {
		return err
	}
	return d.Set(id, "sessionDefaultSettings", "model")
}

func stateDroid(e Env, base string) State {
	d := read(Find("droid").Files(e).Config)
	m := str(d, "sessionDefaultSettings", "model")
	rest, ok := strings.CutPrefix(m, "custom:"+ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok}
}
