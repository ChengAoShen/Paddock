// Package agentcfg knows the coding agents Paddock drives: how to find and
// install each one, where it keeps its config on every OS, how it speaks
// ACP, and how to point it at the gateway (wire.go, wirings.go). Each
// program's own part (its catalog entry, its wiring, what it alone is
// told) is in the file named by its id: claude.go, codex.go, kimi.go…
//
// The facts follow each agent's own docs (checked 2026-12) and magpie's
// agent catalog (MIT), rewritten lean.
package agentcfg

import (
	"errors"
	"fmt"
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
	// ToolsChanged: it asks an MCP server for its tools again when told
	// they changed (notifications/tools/list_changed), so tools added to
	// a running conversation reach it. Seen with the fake model service
	// (2026-12-09): Claude Code 2.1.340, Copilot CLI 1.0.123 and Goose
	// 1.62.0 do; Codex 0.172.0 (both drivers), Qwen Code 0.29.7 and
	// OpenCode 2.4.6 keep the list they were first given, Kimi Code 2.9.1
	// too (SettledTools).
	ToolsChanged bool
	// SettledTools: its conversation keeps the tools it started with even
	// when its program starts again on it (session/load), so only a new
	// conversation has tools added later (Kimi Code 2.9.1).
	SettledTools bool
	// LazyTools: it shows the model an MCP server's tools by name or not
	// at all, loading a tool's description only when used (Qwen Code's
	// tool_search lists names, OpenCode 2's Code Mode only the server's
	// instructions), so more tools cost it a few tokens a request.
	LazyTools bool
	// WritesUnasked: in the mode Paddock's "ask before changes" picks, the
	// program writes and edits files without asking, through the client
	// (fs/write_text_file), and has no setting of its own that would make
	// only Paddock's conversations ask: Paddock asks before each such
	// write itself (agentd, AskWrite).
	WritesUnasked bool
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
	// upgrade takes out what an earlier Paddock wrote into the agent's
	// files and this one no longer wants (Upgrade).
	upgrade func(e Env) error
}

// Upgrade takes out of the agents' files what earlier versions of
// Paddock wrote there and this one no longer wants (Kimi's ask rules,
// kimi.go). agentd runs it as it starts; each part is done once.
func Upgrade(e Env) error {
	var errs []error
	for _, a := range Agents {
		if a.upgrade != nil {
			if err := a.upgrade(e); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", a.Name, err))
			}
		}
	}
	return errors.Join(errs...)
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
	// EditsAsk: it asks before edits in the auto-allow-edits mode too
	// (its request does not say the change is a file's).
	EditsAsk bool `json:"edits_ask,omitempty"`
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

// Agents is the catalog, in display order (each entry is in the file
// named by the program's id).
var Agents = []*Agent{
	claudeAgent,
	codexAgent,
	geminiAgent,
	agyAgent,
	opencodeAgent,
	qwenAgent,
	kimiAgent,
	copilotAgent,
	crushAgent,
	droidAgent,
	dshAgent,
	codewhaleAgent,
	mcodeAgent,
	gooseAgent,
	piAgent,
	hermesAgent,
	openclawAgent,
	qoderAgent,
	clineAgent,
	grokAgent,
	vibeAgent,
	codebuddyAgent,
	cursorAgent,
	kiroAgent,
	auggieAgent,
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
