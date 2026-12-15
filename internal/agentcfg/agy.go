package agentcfg

import (
	"path/filepath"
	"strings"
)

// agyGatewayArgs point agy at the gateway's Gemini entry (its
// capability row's GatewayArgs, and its terminal's).
var agyGatewayArgs = []string{"--settings", `{"modelProvider":"gemini"}`}

var agyAgent = &Agent{
	ID: "antigravity", Name: "Antigravity CLI", Icon: "antigravity", Bin: "agy",
	Docs: "https://antigravity.google/docs/cli/", ACP: []string{"agy", "acp"}, ACPBuiltin: true, // agy 1.5.0+; sign in once with `agy`
	// Through the pool it is given the gateway's Gemini entry and its key
	// (GatewayEnv in capability.go), and needs no Google sign-in.
	ACPInstall: "install Antigravity CLI, then sign in with `agy` (see antigravity.google/docs/cli/acp.md)",
	TUI: &TUI{Command: "agy", Resume: []string{"--conversation", "{session}"}, Model: []string{"--model", "{model}"},
		Gateway: agyGatewayArgs},
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://antigravity.google/cli/install.sh | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://antigravity.google/cli/install.ps1 | iex"},
		{Via: "brew", OS: unix, Cmd: "brew install --cask antigravity-cli"},
		{Via: "winget", OS: []string{"windows"}, Cmd: "winget install Google.AntigravityCLI"},
	},
	Note: "Paddock's own sessions are given the gateway when they start (GOOGLE_GEMINI_BASE_URL, GEMINI_API_KEY and --settings modelProvider=gemini), with no change to agy's files; for agy in a shell, start it with the env `paddock use` prints: it then asks the gateway's Gemini entry (/v1beta/models/...) and no longer uses the Google sign-in, so its remote control needs `paddock restore antigravity`",
	LaunchEnv: func(t Target) []string {
		return []string{"GOOGLE_GEMINI_BASE_URL=" + t.Base, "GEMINI_API_KEY=" + t.Key}
	},
	Files: func(e Env) Files {
		cfg := e.home(".gemini", "config")
		return Files{Config: e.home(".gemini", "antigravity-cli", "settings.json"), Instructions: filepath.Join(cfg, "GEMINI.md"),
			MCP: filepath.Join(cfg, "mcp_config.json"), MCPFormat: "antigravity", MCPKey: []string{"mcpServers"},
			Skills: e.home(".gemini", "antigravity-cli", "skills")}
	},
}

// ---- Antigravity CLI: settings.json custom models (the env does the rest) ----

// agy lists the custom models of customModelsConfig.customModels, keyed by
// name, on modelProvider "gemini"; the endpoint and key come from
// GOOGLE_GEMINI_BASE_URL and GEMINI_API_KEY in its environment (LaunchEnv).
// Shape as magpie verified it with a real agy.
func wireAgy(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	key := ours + "/" + w.Model
	if err := d.Set("gemini", "modelProvider"); err != nil {
		return err
	}
	if err := d.Set(map[string]any{"apiProvider": "API_PROVIDER_GOOGLE_GEMINI", "modelName": w.Model},
		"customModelsConfig", "customModels", key); err != nil {
		return err
	}
	return d.Set(key, "model")
}

func stateAgy(e Env, base string) State {
	d := read(Find("antigravity").Files(e).Config)
	m := str(d, "model")
	rest, ok := strings.CutPrefix(m, ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok && str(d, "modelProvider") == "gemini"}
}
