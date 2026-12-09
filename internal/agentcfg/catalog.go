// Package agentcfg knows the coding agents Paddock drives: how to find and
// install each one, where it keeps its config on every OS, how it speaks
// ACP, and how to point it at the gateway (wire.go, wirings.go).
//
// The facts follow each agent's own docs (checked 2026-12) and magpie's
// agent catalog (MIT), rewritten lean.
package agentcfg

import (
	"os"
	"path/filepath"
	"runtime"

	"paddock/internal/agentcfg/edit"
	"paddock/internal/config"
)

// Agent is one coding agent CLI.
type Agent struct {
	ID   string
	Name string
	// Icon is the agent's key in the LobeHub icon set (@lobehub/icons).
	Icon string
	// Bin is the executable looked up on PATH; VersionArgs print its version.
	Bin         string
	VersionArgs []string
	Docs        string
	// ACP is how Paddock starts the agent as an ACP server over stdio:
	// the agent itself when ACPNative, else an adapter.
	ACP       []string
	ACPNative bool
	// ACPBin is the adapter's own executable: used instead of ACP when it
	// is on PATH, so an installed adapter is not fetched again (Pi's pi-acp).
	ACPBin string
	// NoMCP: the agent refuses a session/new that carries MCP servers
	// (Codewhale 0.1), so its sessions get none: no team tools, no browser.
	NoMCP bool
	// NoAsk: the agent changes files without asking even in Paddock's
	// "ask before changes" mode (it has no mode that asks; found by
	// running OpenCode 2.4, Kimi Code 2.9 and Pi 1.8): said plainly where
	// the mode is chosen, so nobody takes the mode for a safeguard.
	NoAsk bool
	// GatewayOnly: the agent's ACP server is a bridge to its own gateway
	// (OpenClaw), so Paddock wires it to the pool but cannot drive it as a
	// session.
	GatewayOnly bool
	// SignIn is the agent's own sign-in that its sessions need even when
	// wired to the pool, as a short phrase ("a Factory account"); empty
	// when it needs none.
	SignIn string
	// Can is what the program was seen doing under Paddock; nil when it
	// was never run through it.
	Can *Can
	// Install lists one-click installers, best first.
	Install []Installer
	// Note is shown with the agent: caveats of its wiring.
	Note string
	// LaunchEnv is the environment a wired agent must be started with,
	// for one that reads its endpoint only from there (Antigravity).
	LaunchEnv func(t Target) []string

	// Files says where the agent keeps its config on a machine.
	Files func(e Env) Files
	// wire points the agent at the gateway; state reads where it points.
	wire  func(w *Wiring) error
	state func(e Env, base string) State
}

// Can is what a program does under Paddock, found by running it through
// agentd on a fake model service (release/research/AGENT-MATRIX.md),
// not read from its docs. A field left false was seen missing.
type Can struct {
	// Verified is the version it was run at.
	Verified string `json:"verified"`
	// Sessions: Paddock opens conversations with it.
	Sessions bool `json:"sessions,omitempty"`
	// Approvals: "ask before changes" asks.
	Approvals bool `json:"approvals,omitempty"`
	// Diffs: its edits come with the change, shown as a diff.
	Diffs bool `json:"diffs,omitempty"`
	// ModelSwitch: a conversation moves to another of the pool's models
	// in place.
	ModelSwitch bool `json:"model_switch,omitempty"`
	// TeamTools: it is given Paddock's team tools (the `paddock` MCP
	// server).
	TeamTools bool `json:"team_tools,omitempty"`
	// LibraryMCP, Skills: the library's MCP servers and skills reach it.
	LibraryMCP bool `json:"library_mcp,omitempty"`
	Skills     bool `json:"skills,omitempty"`
}

// Files are an agent's user-level config locations ("" = none).
type Files struct {
	Config       string // the settings file a wiring edits
	Instructions string // global instructions (CLAUDE.md, AGENTS.md…)
	MCP          string // the file holding its MCP servers
	MCPFormat    string // the entry shape there, see library
	MCPKey       []string
	Skills       string // its skills folder
	// SkillsAlso is an agent whose skills folder this one reads too, so a
	// skill given there need not be given here.
	SkillsAlso string
}

// Installer is one way to install an agent.
type Installer struct {
	Via string   // npm | brew | script | winget | scoop
	OS  []string // GOOS values it works on; empty = every OS
	Cmd string   // the command line, run by the shell
}

// Env is the machine an agent is looked at on; tests build their own.
type Env struct {
	GOOS    string
	Home    string
	Paddock string // Paddock's config folder (backups, manifests)
	Getenv  func(string) string
	// LookPath finds an executable; nil means exec.LookPath.
	LookPath func(string) (string, error)
}

// System is this machine.
func System() Env {
	h, _ := os.UserHomeDir()
	return Env{GOOS: runtime.GOOS, Home: h, Paddock: config.Home(), Getenv: os.Getenv}
}

func (e Env) env(k string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(k)
}

func (e Env) home(elem ...string) string { return filepath.Join(append([]string{e.Home}, elem...)...) }

// dirEnv is $k when set, else ~/def.
func (e Env) dirEnv(k string, def ...string) string {
	if v := e.env(k); v != "" {
		return v
	}
	return e.home(def...)
}

// xdg is $XDG_CONFIG_HOME, else ~/.config (on every OS: the Node and Go
// agents below use ~/.config on Windows too).
func (e Env) xdg(elem ...string) string {
	base := e.env("XDG_CONFIG_HOME")
	if base == "" {
		base = e.home(".config")
	}
	return filepath.Join(append([]string{base}, elem...)...)
}

func (e Env) appData(elem ...string) string {
	base := e.env("APPDATA")
	if base == "" {
		base = e.home("AppData", "Roaming")
	}
	return filepath.Join(append([]string{base}, elem...)...)
}

func (e Env) localAppData(elem ...string) string {
	base := e.env("LOCALAPPDATA")
	if base == "" {
		base = e.home("AppData", "Local")
	}
	return filepath.Join(append([]string{base}, elem...)...)
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

var unix = []string{"darwin", "linux"}

// Agents is the catalog, in display order.
var Agents = []*Agent{
	{
		ID: "claude", Name: "Claude Code", Icon: "claudecode", Bin: "claude",
		// Claude Code 2.1.340, ACP adapter and built-in driver (2026-12-09)
		Can:  &Can{Verified: "2.1.340", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
		Docs: "https://code.claude.com/docs/en/setup",
		ACP:  []string{"npx", "-y", "@agentclientprotocol/claude-agent-acp"},
		Install: []Installer{
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://claude.ai/install.sh | bash"},
			{Via: "script", OS: []string{"windows"}, Cmd: "irm https://claude.ai/install.ps1 | iex"},
			{Via: "brew", OS: unix, Cmd: "brew install --cask claude-code"},
			{Via: "winget", OS: []string{"windows"}, Cmd: "winget install Anthropic.ClaudeCode"},
			{Via: "npm", Cmd: "npm install -g @anthropic-ai/claude-code"},
		},
		Note: "goes through the gateway like every agent, its own Claude sign-in passed through; --direct puts it back on api.anthropic.com",
		Files: func(e Env) Files {
			d := e.dirEnv("CLAUDE_CONFIG_DIR", ".claude")
			mcp := e.home(".claude.json")
			if v := e.env("CLAUDE_CONFIG_DIR"); v != "" {
				mcp = filepath.Join(v, ".claude.json")
			}
			return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "CLAUDE.md"),
				MCP: mcp, MCPFormat: "claude", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "codex", Name: "Codex CLI", Icon: "codex", Bin: "codex",
		// Codex 0.172.0 (2026-12-09): the model switches in place on the
		// built-in driver (the default), not on the ACP adapter; diffs are
		// apply_patch's, which the fake model did not call
		Can:  &Can{Verified: "0.172.0", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
		Docs: "https://developers.openai.com/codex",
		ACP:  []string{"npx", "-y", "@agentclientprotocol/codex-acp"},
		Install: []Installer{
			{Via: "npm", Cmd: "npm install -g @openai/codex"},
			{Via: "brew", OS: unix, Cmd: "brew install --cask codex"},
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://chatgpt.com/codex/install.sh | sh"},
			{Via: "script", OS: []string{"windows"}, Cmd: "irm https://chatgpt.com/codex/install.ps1 | iex"},
		},
		Files: func(e Env) Files {
			d := e.dirEnv("CODEX_HOME", ".codex")
			cfg := filepath.Join(d, "config.toml")
			return Files{Config: cfg, Instructions: filepath.Join(d, "AGENTS.md"),
				MCP: cfg, MCPFormat: "codex", MCPKey: []string{"mcp_servers"}, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "gemini", Name: "Gemini CLI (legacy)", Icon: "geminicli", Bin: "gemini",
		Docs: "https://geminicli.com/docs/", ACP: []string{"gemini", "--acp"}, ACPNative: true,
		Install: []Installer{
			{Via: "npm", Cmd: "npm install -g @google/gemini-cli"},
			{Via: "brew", OS: unix, Cmd: "brew install gemini-cli"},
		},
		Note: "legacy: Google moved Gemini CLI users to Antigravity CLI (agy) on 2026-06-18; the gateway has no Gemini-format entry yet",
		Files: func(e Env) Files {
			d := e.home(".gemini")
			cfg := filepath.Join(d, "settings.json")
			return Files{Config: cfg, Instructions: filepath.Join(d, "GEMINI.md"),
				MCP: cfg, MCPFormat: "gemini", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "agy", Name: "Antigravity CLI", Icon: "antigravity", Bin: "agy",
		Docs: "https://antigravity.google/docs/cli/", ACP: []string{"agy", "acp"}, ACPNative: true, // agy 1.5.0+; sign in once with `agy`
		Install: []Installer{
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://antigravity.google/cli/install.sh | bash"},
			{Via: "script", OS: []string{"windows"}, Cmd: "irm https://antigravity.google/cli/install.ps1 | iex"},
			{Via: "brew", OS: unix, Cmd: "brew install --cask antigravity-cli"},
			{Via: "winget", OS: []string{"windows"}, Cmd: "winget install Google.AntigravityCLI"},
		},
		Note: "agy takes the endpoint and key only from its environment: start it with the env `paddock use` prints (agentd sets it); wired, it no longer uses the Google sign-in, so its remote control needs `paddock restore agy`; the gateway has no Gemini-format entry yet",
		LaunchEnv: func(t Target) []string {
			return []string{"GOOGLE_GEMINI_BASE_URL=" + t.Base, "GEMINI_API_KEY=" + t.Key}
		},
		Files: func(e Env) Files {
			cfg := e.home(".gemini", "config")
			return Files{Config: e.home(".gemini", "antigravity-cli", "settings.json"), Instructions: filepath.Join(cfg, "GEMINI.md"),
				MCP: filepath.Join(cfg, "mcp_config.json"), MCPFormat: "antigravity", MCPKey: []string{"mcpServers"},
				Skills: e.home(".gemini", "antigravity-cli", "skills")}
		},
	},
	{
		ID: "opencode", Name: "OpenCode", Icon: "opencode", Bin: "opencode",
		// OpenCode 2.4.6 (2026-12-09): it asks, with diffs, when its session
		// is told permission "ask" (agentcfg.Apply, OPENCODE_CONFIG_CONTENT)
		Can:  &Can{Verified: "2.4.6", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
		Docs: "https://opencode.ai/docs", ACP: []string{"opencode", "acp"}, ACPNative: true,
		Install: []Installer{
			{Via: "npm", Cmd: "npm install -g @opencode/cli"},
			{Via: "brew", OS: unix, Cmd: "brew install opencode"},
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://opencode.ai/v2/install | bash"},
		},
		Files: func(e Env) Files {
			d := e.xdg("opencode")
			cfg := filepath.Join(d, "opencode.json")
			if c := filepath.Join(d, "opencode.jsonc"); !exists(cfg) && exists(c) {
				cfg = c
			}
			return Files{Config: cfg, Instructions: filepath.Join(d, "AGENTS.md"),
				MCP: cfg, MCPFormat: "opencode", MCPKey: []string{"mcp", "servers"},
				Skills: filepath.Join(d, "skills"), SkillsAlso: "claude"}
		},
	},
	{
		ID: "qwen", Name: "Qwen Code", Icon: "qwen", Bin: "qwen",
		// Qwen Code 0.29.7 (2026-12-09)
		Can:  &Can{Verified: "0.29.7", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
		Docs: "https://qwenlm.github.io/qwen-code-docs/", ACP: []string{"qwen", "--acp"}, ACPNative: true,
		Install: []Installer{
			{Via: "npm", Cmd: "npm install -g @qwen-code/qwen-code"},
			{Via: "brew", OS: unix, Cmd: "brew install qwen-code"},
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh | bash"},
			{Via: "script", OS: []string{"windows"}, Cmd: "irm https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.ps1 | iex"},
		},
		Files: func(e Env) Files {
			d := e.dirEnv("QWEN_HOME", ".qwen")
			cfg := filepath.Join(d, "settings.json")
			return Files{Config: cfg, Instructions: filepath.Join(d, "QWEN.md"),
				MCP: cfg, MCPFormat: "gemini", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "kimi", Name: "Kimi Code", Icon: "kimi", Bin: "kimi",
		// Kimi Code 2.9.1 (2026-12-09): it asks before writes and edits once
		// wired (the ask rules of kimiAsk)
		Can:  &Can{Verified: "2.9.1", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
		Docs: "https://www.kimi.com/code/docs/en/kimi-code-cli/", ACP: []string{"kimi", "acp"}, ACPNative: true,
		Install: []Installer{
			{Via: "npm", Cmd: "npm install -g @moonshot-ai/kimi-code"},
			{Via: "brew", OS: unix, Cmd: "brew install kimi-code"},
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://code.kimi.com/kimi-code/install.sh | bash"},
			{Via: "script", OS: []string{"windows"}, Cmd: "irm https://code.kimi.com/kimi-code/install.ps1 | iex"},
		},
		Files: func(e Env) Files {
			d := kimiDir(e)
			return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"),
				MCP: filepath.Join(d, "mcp.json"), MCPFormat: "kimi", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "copilot", Name: "GitHub Copilot CLI", Icon: "githubcopilot", Bin: "copilot",
		// Copilot CLI 1.0.123 (2026-12-09)
		Can:  &Can{Verified: "1.0.123", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
		Docs: "https://docs.github.com/en/copilot/how-tos/copilot-cli", ACP: []string{"copilot", "--acp"}, ACPNative: true,
		Install: []Installer{
			{Via: "npm", Cmd: "npm install -g @github/copilot"},
			{Via: "brew", OS: unix, Cmd: "brew install --cask copilot-cli"},
			{Via: "winget", OS: []string{"windows"}, Cmd: "winget install GitHub.Copilot"},
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://gh.io/copilot-install | bash"},
		},
		Files: func(e Env) Files {
			d := e.dirEnv("COPILOT_HOME", ".copilot")
			return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "copilot-instructions.md"),
				MCP: filepath.Join(d, "mcp-config.json"), MCPFormat: "copilot", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "crush", Name: "Crush", Icon: "crush", Bin: "crush",
		// Crush 0.105.0 (2026-12-09): no ACP; wired, and given the library
		Can:  &Can{Verified: "0.105.0", LibraryMCP: true},
		Docs: "https://crush.charm.land/",
		// no ACP in Crush itself; it is listed for wiring and the library
		Install: []Installer{
			{Via: "brew", OS: unix, Cmd: "brew install charmbracelet/tap/crush"},
			{Via: "winget", OS: []string{"windows"}, Cmd: "winget install charmbracelet.crush"},
			{Via: "npm", Cmd: "npm install -g @charmland/crush"},
		},
		Note: "no ACP server yet",
		Files: func(e Env) Files {
			// ~/.config on every OS (%LOCALAPPDATA%\crush is its data
			// file, crushData): Crush 0.105.0, internal/config/load.go GlobalConfig
			cfg := e.xdg("crush", "crush.json")
			if v := e.env("CRUSH_GLOBAL_CONFIG"); v != "" {
				cfg = filepath.Join(v, "crush.json")
			}
			return Files{Config: cfg, Instructions: e.xdg("crush", "CRUSH.md"),
				MCP: cfg, MCPFormat: "crush", MCPKey: []string{"mcp"},
				Skills: filepath.Join(filepath.Dir(cfg), "skills"), SkillsAlso: "claude"}
		},
	},
	{
		ID: "droid", Name: "Factory Droid", Icon: "factory", Bin: "droid",
		Docs: "https://docs.factory.ai/cli", ACP: []string{"droid", "exec", "--output-format", "acp"}, ACPNative: true,
		// droid exec asks for a Factory sign-in before anything, wired or not
		SignIn: "a Factory account (run droid once and sign in)",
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
	},
	{
		// DeepSeek's own harness; its config is a YAML patch list Paddock
		// doesn't edit yet, so it is wired from its Models page
		ID: "dsh", Name: "DeepSeek Harness", Icon: "deepseek", Bin: "dsh",
		Docs: "https://github.com/deepseek-ai/deepseek-harness", ACP: []string{"dsh", "acp"}, ACPNative: true,
		Install: []Installer{{Via: "npm", Cmd: "npm install -g @deepseek-ai/dsh"}},
		Note:    "wire by hand: Models page > Add model provider, OpenAI Chat, base URL http://127.0.0.1:3535/v1, key paddock",
		Files: func(e Env) Files {
			d := e.dirEnv("DSH_HOME", ".dsh")
			return Files{Config: filepath.Join(d, "profiles", "default", "cordis.patch.yml"),
				Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "codewhale", Name: "Codewhale", Icon: "deepseek", Bin: "codewhale",
		// Codewhale 0.10.4 (2026-12-09): the library's MCP servers through
		// its own mcp.json; skills did not reach its requests
		Can:  &Can{Verified: "0.10.4", Sessions: true, Approvals: true, LibraryMCP: true},
		Docs: "https://github.com/codewhale-hq/Codewhale", ACP: []string{"codewhale", "serve", "--acp"}, ACPNative: true,
		// codewhale serve --acp answers session/new with an error when
		// mcpServers is not empty (0.1.x)
		NoMCP: true,
		Install: []Installer{
			{Via: "npm", Cmd: "npm install -g codewhale"},
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://codewhale.net/install.sh | sh"},
			{Via: "winget", OS: []string{"windows"}, Cmd: "winget install --id HunterBown.CodeWhale --exact --source winget"},
			{Via: "scoop", OS: []string{"windows"}, Cmd: "scoop install codewhale"},
		},
		Files: func(e Env) Files {
			d := e.dirEnv("CODEWHALE_HOME", ".codewhale")
			return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"),
				MCP: filepath.Join(d, "mcp.json"), MCPFormat: "plain", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "mcode", Name: "MiniMax Code", Icon: "minimax", Bin: "mcode",
		Docs: "https://agent.minimax.io/docs/cli/", ACP: []string{"mcode", "acp"}, ACPNative: true,
		Install: []Installer{
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://filecdn.minimax.chat/public/install.sh | bash"},
			{Via: "script", OS: []string{"windows"}, Cmd: "irm https://filecdn.minimax.chat/public/install.ps1 | iex"},
			{Via: "npm", Cmd: "npm install -g @minimax-ai/code"},
		},
		Note: "wire with its own CLI: MCODE_PROVIDER_API_KEY=paddock mcode provider add --name paddock --base-url http://127.0.0.1:3535/v1 --api-format openai-responses --model MODEL --use",
		Files: func(e Env) Files {
			d := e.dirEnv("MINIMAX_DATA_DIR", ".minimax")
			return Files{Config: filepath.Join(d, "config.yaml"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "goose", Name: "Goose", Icon: "goose", Bin: "goose",
		// Goose 1.62.0 (2026-12-09): its ACP sends no diff content
		Can:  &Can{Verified: "1.62.0", Sessions: true, Approvals: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
		Docs: "https://goose-docs.ai/docs/", ACP: []string{"goose", "acp"}, ACPNative: true,
		Install: []Installer{
			{Via: "brew", OS: unix, Cmd: "brew install block-goose-cli"},
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://github.com/aaif-goose/goose/releases/download/stable/download_cli.sh | CONFIGURE=false bash"},
			{Via: "script", OS: []string{"windows"}, Cmd: "Invoke-WebRequest -Uri https://raw.githubusercontent.com/aaif-goose/goose/main/download_cli.ps1 -OutFile $env:TEMP\\download_cli.ps1; & $env:TEMP\\download_cli.ps1"},
		},
		Files: func(e Env) Files {
			cfg := gooseConfig(e)
			return Files{Config: cfg, Instructions: filepath.Join(filepath.Dir(cfg), ".goosehints"),
				MCP: cfg, MCPFormat: "goose", MCPKey: []string{"extensions"},
				// Goose reads skills from the shared ~/.agents/skills
				Skills: e.home(".agents", "skills")}
		},
	},
	{
		// Pi (earendil-works/pi): ACP through the pi-acp adapter, which runs
		// `pi --mode rpc`; providers in models.json, the default in settings.json
		ID: "pi", Name: "Pi", Icon: "pi", Bin: "pi",
		// Pi 1.8.0 with pi-acp 0.0.35 (2026-12-09): no MCP; it asks before
		// writes, edits and commands once wired (the extension of piAsk),
		// but in edit mode too: pi-acp's question names no file
		Can: &Can{Verified: "1.8.0", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, Skills: true},
		// The installed pi-acp when there is one; else npx, pinned to the
		// version checked with Pi 1.8 (unpinned, npx fetches the newest at
		// every start).
		Docs: "https://pi.dev", ACP: []string{"npx", "-y", "pi-acp@0.0.35"}, ACPBin: "pi-acp",
		Install: []Installer{
			{Via: "script", OS: unix, Cmd: "curl -fsSL https://pi.dev/install.sh | sh"},
			{Via: "npm", Cmd: "npm install -g --ignore-scripts @earendil-works/pi-coding-agent pi-acp@0.0.35"},
		},
		Files: func(e Env) Files {
			d := e.dirEnv("PI_CODING_AGENT_DIR", ".pi", "agent")
			return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
		},
	}, {
		ID: "hermes", Name: "Hermes Agent", Icon: "nousresearch", Bin: "hermes",
		// Hermes Agent 2026.9.24 (2026-12-09): its ACP takes the MCP
		// servers but its tool search never finds them
		Can:  &Can{Verified: "2026.9.24", Sessions: true, Approvals: true, ModelSwitch: true, Skills: true},
		Docs: "https://hermes-agent.nousresearch.com/docs/", ACP: []string{"hermes", "acp"}, ACPNative: true,
		Install: []Installer{{Via: "script", OS: unix, Cmd: "curl -fsSL https://raw.githubusercontent.com/NousResearch/hermes-agent/main/scripts/install.sh | bash"}},
		Files: func(e Env) Files {
			d := e.dirEnv("HERMES_HOME", ".hermes")
			if e.GOOS == "windows" && e.env("HERMES_HOME") == "" {
				d = e.localAppData("hermes")
			}
			return Files{Config: filepath.Join(d, "config.yaml"), Instructions: filepath.Join(d, "SOUL.md"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "openclaw", Name: "OpenClaw", Icon: "openclaw", Bin: "openclaw",
		Docs: "https://docs.openclaw.ai", ACP: []string{"openclaw", "acp"}, ACPNative: true,
		Install: []Installer{{Via: "npm", Cmd: "npm install -g openclaw"}},
		Note:    "a personal assistant on chat apps; its ACP server is a bridge to its own gateway, so Paddock wires it to the pool and you use it from its own app",
		// openclaw acp needs the OpenClaw gateway running and paired
		GatewayOnly: true,
		Files: func(e Env) Files {
			d := e.dirEnv("OPENCLAW_STATE_DIR", ".openclaw")
			cfg := filepath.Join(d, "openclaw.json")
			if v := e.env("OPENCLAW_CONFIG_PATH"); v != "" {
				cfg = v
			}
			return Files{Config: cfg, Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "qoder", Name: "Qoder CLI", Icon: "qoder", Bin: "qodercli",
		Docs: "https://docs.qoder.com/cli", ACP: []string{"qodercli", "--acp"}, ACPNative: true,
		// qodercli runs only on Qoder's own models, after its own login
		SignIn:  "a Qoder account (run qodercli and use /login)",
		Install: []Installer{{Via: "npm", Cmd: "npm install -g @qoder-ai/qodercli"}},
		Files: func(e Env) Files {
			d := e.dirEnv("QODER_CONFIG_DIR", ".qoder")
			return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "cline", Name: "Cline CLI", Icon: "cline", Bin: "cline",
		Docs: "https://docs.cline.bot/cline-cli", ACP: []string{"cline", "--acp"}, ACPNative: true,
		Install: []Installer{{Via: "npm", Cmd: "npm install -g cline"}},
		Note:    "wire by hand: its openai-compatible provider, base URL http://127.0.0.1:3535/v1, key paddock",
		Files: func(e Env) Files {
			d := e.dirEnv("CLINE_DIR", ".cline")
			return Files{Config: filepath.Join(d, "data", "settings", "providers.json"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "grok", Name: "Grok Build", Icon: "grok", Bin: "grok",
		Docs: "https://x.ai/cli", ACP: []string{"grok", "agent", "stdio"}, ACPNative: true,
		Install: []Installer{{Via: "npm", Cmd: "npm install -g @xai-official/grok"}},
		Files: func(e Env) Files {
			d := e.dirEnv("GROK_HOME", ".grok")
			return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "vibe", Name: "Mistral Vibe", Icon: "mistral", Bin: "vibe",
		Docs: "https://docs.mistral.ai/vibe", ACP: []string{"vibe-acp"}, ACPNative: true,
		Install: []Installer{{Via: "script", Cmd: "uv tool install mistral-vibe"}, {Via: "script", OS: unix, Cmd: "curl -LsSf https://mistral.ai/vibe/install.sh | bash"}},
		Files: func(e Env) Files {
			d := e.dirEnv("VIBE_HOME", ".vibe")
			return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "codebuddy", Name: "CodeBuddy Code", Icon: "codebuddy", Bin: "codebuddy",
		Docs: "https://www.codebuddy.ai/docs/cli", ACP: []string{"codebuddy", "--acp"}, ACPNative: true,
		Install: []Installer{{Via: "npm", Cmd: "npm install -g @tencent-ai/codebuddy-code"}},
		Files: func(e Env) Files {
			d := e.dirEnv("CODEBUDDY_CONFIG_DIR", ".codebuddy")
			return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "CODEBUDDY.md"), Skills: filepath.Join(d, "skills")}
		},
	},
	{
		ID: "cursor", Name: "Cursor CLI", Icon: "cursor", Bin: "cursor-agent",
		Docs: "https://cursor.com/docs/cli", ACP: []string{"cursor-agent", "acp"}, ACPNative: true,
		Install: []Installer{{Via: "script", OS: unix, Cmd: "curl https://cursor.com/install -fsS | bash"}},
		Note:    "runs on Cursor's own models and sign-in",
		Files: func(e Env) Files {
			// its MCP servers are Cursor's ~/.cursor/mcp.json, which the library reads as the editor's
			return Files{Config: e.home(".cursor", "cli-config.json")}
		},
	},
	{
		ID: "kiro", Name: "Kiro CLI", Icon: "kiro", Bin: "kiro-cli",
		Docs: "https://kiro.dev/docs/cli", ACP: []string{"kiro-cli", "acp"}, ACPNative: true,
		Install: []Installer{{Via: "script", OS: unix, Cmd: "curl -fsSL https://cli.kiro.dev/install | bash"}},
		Note:    "runs on Kiro's own models and sign-in",
		Files: func(e Env) Files {
			return Files{Instructions: e.home(".kiro", "steering", "AGENTS.md")}
		},
	},
	{
		ID: "auggie", Name: "Auggie (Augment)", Icon: "augment", Bin: "auggie",
		Docs: "https://docs.augmentcode.com/cli", ACP: []string{"auggie", "--acp"}, ACPNative: true,
		Install: []Installer{{Via: "npm", Cmd: "npm install -g @augmentcode/auggie"}},
		Note:    "runs on Augment's own models and sign-in",
		Files: func(e Env) Files {
			return Files{Config: e.home(".augment", "settings.json")}
		},
	},
}

// Find returns the agent with that id (or a common alias).
func Find(id string) *Agent {
	switch id {
	case "claude-code", "cc":
		id = "claude"
	case "gemini-cli":
		id = "gemini"
	case "qwen-code":
		id = "qwen"
	case "kimi-code", "kimi-cli":
		id = "kimi"
	case "copilot-cli", "gh-copilot":
		id = "copilot"
	case "factory", "factory-droid":
		id = "droid"
	case "antigravity", "antigravity-cli":
		id = "agy"
	case "deepseek", "deepseek-harness":
		id = "dsh"
	case "minimax", "minimax-code":
		id = "mcode"
	}
	for _, a := range Agents {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// kimiDir is the new Kimi Code's folder ($KIMI_CODE_HOME, ~/.kimi-code),
// or the old kimi-cli's ~/.kimi where only that one is there.
func kimiDir(e Env) string {
	if v := e.env("KIMI_CODE_HOME"); v != "" {
		return v
	}
	d := e.home(".kimi-code")
	if old := e.home(".kimi"); !exists(d) && exists(filepath.Join(old, "config.toml")) {
		return old
	}
	return d
}

func gooseConfig(e Env) string {
	if e.GOOS == "windows" {
		return e.appData("Block", "goose", "config", "config.yaml")
	}
	return e.xdg("goose", "config.yaml")
}

// read opens a config file read-only; nil when missing or unreadable.
func read(path string) edit.Doc {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	d, err := edit.Open(edit.FormatOf(path), b)
	if err != nil {
		return nil
	}
	return d
}
