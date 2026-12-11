package agentd

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"paddock/internal/agentcfg"
)

// Agent is a coding agent Paddock can drive over ACP.
type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Icon is the LobeHub icon key (@lobehub/icons-static-svg file name).
	Icon    string            `json:"icon"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	// GatewayEnv is added when a session is pointed at Paddock's gateway.
	// "{gateway}" becomes the gateway's base URL and "{session}" the
	// Paddock session id (which the gateway's routing log names the
	// session's requests by: a header, or the /s/<id>/ path prefix).
	GatewayEnv map[string]string `json:"gateway_env,omitempty"`
	// AuthMethod is the ACP auth method to use when the agent asks for
	// sign-in; empty picks the first one the agent can do by itself.
	AuthMethod string `json:"auth_method,omitempty"`
	// Install tells the user how to get the agent when Command is missing.
	Install string `json:"install,omitempty"`
	// Needs is the agent's own program when Command is an adapter run
	// through npx (Claude Code, Codex, Pi): it must be on PATH as well.
	Needs string `json:"needs,omitempty"`
	// Native names Paddock's built-in driver of the agent's own protocol
	// ("claude", "codex"), when there is one: sessions can use it instead
	// of Command (CreateRequest.Driver, the agent's default Driver).
	Native string `json:"native,omitempty"`
	// Installed is filled in when listing: Command (and Needs) were found
	// on PATH.
	Installed bool `json:"installed"`
	// Defaults are the agent's defaults (model, mode, effort, direct,
	// device), filled in by Manager.Agents.
	Defaults *agentcfg.Default `json:"defaults,omitempty"`
	// Reported is what the agent offered when a session of it last became
	// ready (its modes, models and config options), through the driver its
	// defaults name; filled in by Manager.Agents, absent until one has run.
	Reported *Reported `json:"reported,omitempty"`
	// Tunable says which working settings Paddock can give the agent
	// (through the driver its defaults name), and in which unit: what the
	// defaults editor offers. Filled in by Manager.Agents.
	Tunable agentcfg.Caps `json:"tunable,omitzero"`
	// UserDefaultMode is the permission mode the person's own Claude Code
	// defaults to (settings.json permissions.defaultMode) when it is not the
	// plain default: Paddock sessions do not inherit it, the app offers it.
	UserDefaultMode string `json:"user_default_mode,omitempty"`
	// TUI is the agent's own terminal interface, for terminal mode.
	TUI *TUI `json:"tui,omitempty"`
	// Modes maps Paddock's permission modes (ask, edit, plan, auto, bypass) to
	// the agent's own ACP modes; agents without one are guessed from the
	// modes they report.
	Modes *ModeMap `json:"modes,omitempty"`
	// NoMCP: the agent refuses MCP servers in session/new, so its sessions
	// get none (no team tools, no browser).
	NoMCP bool `json:"no_mcp,omitempty"`
	// NoAsk: the agent changes files without asking in any mode.
	NoAsk bool `json:"no_ask,omitempty"`
	// GatewayOnly: the agent is wired to the pool but cannot be driven as
	// a session (its ACP server bridges to its own gateway).
	GatewayOnly bool `json:"gateway_only,omitempty"`
	// SignIn is the agent's own sign-in its sessions need, when any.
	SignIn string `json:"sign_in,omitempty"`
	// Can is what the program was seen doing under Paddock (the catalog's
	// record, with the version it was run at).
	Can *agentcfg.Can `json:"can,omitempty"`
}

// TUI says how to run an agent's own interface in a terminal, continuing
// a session's conversation. In the argument lists "{session}" becomes the
// agent's session id (the ACP session id: the adapters use the agent's
// own conversation id), "{model}" the session's model, "{gateway}"
// Paddock's gateway URL and "{paddock}" the Paddock session id.
type TUI struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	// Resume continues the conversation {session}; empty when the agent
	// cannot resume one by id.
	Resume []string `json:"resume,omitempty"`
	// New starts a new conversation with the id {session} that Paddock
	// picks (so conversation mode can load it later).
	New []string `json:"new,omitempty"`
	// Model picks the model (when the session has one).
	Model []string `json:"model,omitempty"`
	// Gateway points the agent at Paddock's gateway when the session goes
	// through it (on top of the agent's GatewayEnv, which applies too).
	Gateway []string `json:"gateway,omitempty"`
	// Env is added to the agent's environment.
	Env map[string]string `json:"env,omitempty"`
}

// Builtins are the agents Paddock knows how to launch. Claude Code and
// Codex speak ACP through adapters published by the ACP project;
// Antigravity CLI, Gemini CLI, OpenCode and Qwen Code speak it natively.
// Any other ACP agent (e.g. a DeepSeek-native one) is added through
// agents.json with its command, args and icon key.
func Builtins() []Agent {
	claude := Agent{
		ID: "claude", Name: "Claude Code", Icon: "claudecode", Native: "claude",
		Command: "npx", Args: []string{"-y", "@agentclientprotocol/claude-agent-acp"},
		GatewayEnv: agentcfg.Cap("claude").GatewayEnv,
		Install:    "npm i -g @agentclientprotocol/claude-agent-acp (needs Claude Code signed in)",
		Needs:      "claude",
		// claude --resume <id> continues the same session id (unless
		// --fork-session); --session-id starts one with an id we pick.
		TUI: &TUI{Command: "claude", Resume: []string{"--resume", "{session}"}, New: []string{"--session-id", "{session}"},
			Model: []string{"--model", "{model}"}},
		Modes: &ModeMap{Ask: []string{"default"}, Edit: []string{"acceptEdits"}, Plan: []string{"plan"}, Bypass: []string{"bypassPermissions"},
			// Claude Code's own auto mode (offered for some models and plans).
			Auto: []string{"auto"}},
	}
	// Reuse the installed Claude Code rather than the adapter's bundled copy.
	if p, err := exec.LookPath("claude"); err == nil {
		claude.Env = map[string]string{"CLAUDE_CODE_EXECUTABLE": p}
	}
	return withCan(withCatalog([]Agent{
		claude,
		{
			ID: "codex", Name: "Codex", Icon: "codex", Native: "codex",
			Command: "npx", Args: []string{"-y", "@agentclientprotocol/codex-acp"},
			GatewayEnv: agentcfg.Cap("codex").GatewayEnv,
			Install:    "npm i -g @agentclientprotocol/codex-acp (needs Codex signed in)",
			Needs:      "codex",
			// The adapter's session id is the Codex thread id: codex resume <id>.
			TUI: &TUI{Command: "codex", Resume: []string{"resume", "{session}"}, Model: []string{"-m", "{model}"},
				// The built-in provider: openai_base_url moves no other.
				Gateway: []string{"-c", `openai_base_url="{gateway}/s/{paddock}/v1"`, "-c", `model_provider="openai"`}},
			// codex-acp 2.x: read-only / workspace-write / agent (auto review) /
			// agent-full-access; older: read-only / auto / full-access.
			// Planning is its collaboration mode (a config option), on top
			// of read-only.
			Modes: &ModeMap{Ask: []string{"read-only"}, Edit: []string{"workspace-write", "auto"}, Plan: []string{"read-only"},
				Bypass:     []string{"agent-full-access", "full-access"},
				PlanOption: &PlanOption{ID: "collaboration_mode", On: "plan", Off: "default"}},
		},
		{
			// Antigravity CLI's native ACP server (v1.5.0+); it reuses the
			// sign-in from `agy` (or `agy acp --login`).
			ID: "antigravity", Name: "Antigravity CLI", Icon: "antigravity",
			Command: "agy", Args: []string{"acp"},
			// Through the pool it is given the gateway's Gemini entry and
			// its key (agentcfg's table), and needs no Google sign-in.
			GatewayEnv: agentcfg.Cap("antigravity").GatewayEnv,
			Install:    "install Antigravity CLI, then sign in with `agy` (see antigravity.google/docs/cli/acp.md)",
			TUI: &TUI{Command: "agy", Resume: []string{"--conversation", "{session}"}, Model: []string{"--model", "{model}"},
				Gateway: agentcfg.Cap("antigravity").GatewayArgs},
		},
		{
			// Legacy: superseded by Antigravity CLI.
			ID: "gemini", Name: "Gemini CLI (legacy)", Icon: "geminicli",
			Command: "gemini", Args: []string{"--acp"},
			Install: "npm i -g @google/gemini-cli",
			TUI:     &TUI{Command: "gemini", Resume: []string{"--resume", "{session}"}, Model: []string{"--model", "{model}"}},
		},
		{
			ID: "opencode", Name: "OpenCode", Icon: "opencode",
			Command: "opencode", Args: []string{"acp"},
			Install: "npm i -g @opencode/cli", // OpenCode 2 (opencode-ai is 1.x)
			TUI:     &TUI{Command: "opencode", Resume: []string{"--session", "{session}"}},
		},
		{
			ID: "qwen", Name: "Qwen Code", Icon: "qwen",
			Command: "qwen", Args: []string{"--acp"},
			Install: "npm i -g @qwen-code/qwen-code",
			TUI:     &TUI{Command: "qwen", Resume: []string{"--resume", "{session}"}, Model: []string{"--model", "{model}"}},
		},
	}))
}

// withCan gives each agent the catalog's record of what it can do.
func withCan(list []Agent) []Agent {
	for i, a := range list {
		for _, c := range agentcfg.Agents {
			if RegistryID(c.ID) == a.ID {
				list[i].Can = c.Can
			}
		}
	}
	return list
}

// RegistryID is the one id a program goes by (agentcfg.CanonicalID): an
// older name of it ("agy" for Antigravity CLI) becomes that id, so a
// program is never listed twice.
func RegistryID(id string) string { return agentcfg.CanonicalID(id) }

// CanonicalID is RegistryID: every place that takes an agent id accepts
// any name of the program and goes through it.
func CanonicalID(id string) string { return agentcfg.CanonicalID(id) }

// catalogModes are the modes of catalog agents whose names the guess gets
// wrong: Goose's are auto (runs everything), approve and smart_approve, so
// "ask before changes" found none and left it on auto (seen with Goose 1.62).
var catalogModes = map[string]*ModeMap{
	"goose": {Ask: []string{"approve"}, Edit: []string{"smart_approve"}, Bypass: []string{"auto"}},
	// Kimi Code 2.9.1: default (manual) asks, with the ask rules its
	// wiring writes (agentcfg kimiAsk), before writes and edits too, and
	// Paddock lets edits inside the workspace through in edit mode; auto
	// asks nothing (its yolo still asks before risky commands).
	"kimi": {Ask: []string{"default"}, Edit: []string{"default"}, Plan: []string{"plan"}, Bypass: []string{"auto"}},
}

// withCatalog adds the catalog's other ACP agents (Kimi Code, Copilot CLI,
// Droid, DeepSeek Harness, Codewhale, MiniMax Code, Goose…), started with
// their own ACP command; they reach the gateway through their wiring
// (agentcfg), not through GatewayEnv.
func withCatalog(list []Agent) []Agent {
	have := map[string]bool{}
	for _, a := range list {
		have[a.ID] = true
	}
	for _, c := range agentcfg.Agents {
		if have[RegistryID(c.ID)] || len(c.ACP) == 0 {
			continue
		}
		a := Agent{ID: c.ID, Name: c.Name, Icon: c.Icon, Command: c.ACP[0], Args: append([]string(nil), c.ACP[1:]...),
			NoMCP: c.NoMCP, NoAsk: c.NoAsk, GatewayOnly: c.GatewayOnly, SignIn: c.SignIn}
		if c.ACPBin != "" {
			if p, err := exec.LookPath(c.ACPBin); err == nil {
				a.Command, a.Args = p, nil
			}
		}
		a.Modes = catalogModes[c.ID]
		if len(c.Install) > 0 {
			a.Install = c.Install[0].Cmd
		}
		if !c.ACPNative && c.Bin != "" && c.Bin != a.Command {
			a.Needs = c.Bin // e.g. pi under pi-acp
		}
		list = append(list, a)
	}
	return list
}

// Registry holds the known agents: the built-ins, overridden or extended
// by agents.json in Paddock's home (a JSON array of Agent).
type Registry struct {
	agents map[string]Agent
}

// LoadRegistry reads agents.json from home; a missing file means the
// built-ins only. An entry with a built-in's id replaces the fields it sets.
func LoadRegistry(home string) (*Registry, error) {
	r := &Registry{agents: map[string]Agent{}}
	for _, a := range Builtins() {
		r.agents[a.ID] = a
	}
	b, err := os.ReadFile(filepath.Join(home, "agents.json"))
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	var extra []Agent
	if err := json.Unmarshal(b, &extra); err != nil {
		return nil, err
	}
	for _, a := range extra {
		base := r.agents[a.ID]
		if a.Name != "" {
			base.Name = a.Name
		}
		if a.Icon != "" {
			base.Icon = a.Icon
		}
		if a.Command != "" {
			base.Command, base.Args = a.Command, a.Args
		}
		for k, v := range a.Env {
			if base.Env == nil {
				base.Env = map[string]string{}
			}
			base.Env[k] = v
		}
		if a.GatewayEnv != nil {
			base.GatewayEnv = a.GatewayEnv
		}
		if a.AuthMethod != "" {
			base.AuthMethod = a.AuthMethod
		}
		if a.TUI != nil {
			base.TUI = a.TUI
		}
		if a.Modes != nil {
			base.Modes = a.Modes
		}
		base.ID = a.ID
		r.agents[a.ID] = base
	}
	return r, nil
}

// Add registers or replaces an agent (used by tests and embedders).
func (r *Registry) Add(a Agent) { r.agents[a.ID] = a }

// Get finds an agent by id.
func (r *Registry) Get(id string) (Agent, bool) {
	a, ok := r.agents[id]
	if !ok {
		a, ok = r.agents[CanonicalID(id)]
	}
	if ok {
		_, err := exec.LookPath(a.Command)
		a.Installed = err == nil
		if a.Needs != "" {
			_, err := exec.LookPath(a.Needs)
			a.Installed = a.Installed && err == nil
		}
	}
	return a, ok
}

// List returns every agent, sorted by id, with Installed filled in.
func (r *Registry) List() []Agent {
	var out []Agent
	for id := range r.agents {
		a, _ := r.Get(id)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// env builds the agent's extra environment for a session.
func (a Agent) env(session, gateway string, extra map[string]string) []string {
	return envList(a.envMap(session, gateway, extra))
}

// envList is an environment as sorted "KEY=value" lines.
func envList(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// routed is a for a session on model: "{as}" of its GatewayEnv filled in
// with the path that names the model to the gateway (agentcfg.RoutePath).
func (a Agent) routed(model string) Agent {
	if len(a.GatewayEnv) == 0 {
		return a
	}
	as := agentcfg.RoutePath(a.ID, model)
	env := make(map[string]string, len(a.GatewayEnv))
	for k, v := range a.GatewayEnv {
		env[k] = strings.ReplaceAll(v, "{as}", as)
	}
	a.GatewayEnv = env
	return a
}

// envMap is env by name.
func (a Agent) envMap(session, gateway string, extra map[string]string) map[string]string {
	m := map[string]string{}
	for k, v := range a.Env {
		m[k] = v
	}
	if gateway != "" {
		for k, v := range a.GatewayEnv {
			m[k] = strings.NewReplacer("{gateway}", gateway, "{session}", session, "{key}", gatewayKey, "{as}", "").Replace(v)
		}
	}
	for k, v := range extra {
		m[k] = v
	}
	m["PADDOCK_SESSION"] = session
	return m
}

// NativeAgent is how a session runs agent a through Paddock's built-in
// driver: this executable with "acp-native <driver>", the agent's own CLI
// reached the same way it would be (PATH, CLAUDE_CODE_EXECUTABLE), the
// gateway given the way that driver takes it.
func NativeAgent(a Agent, self string) Agent {
	if a.Native == "" || self == "" {
		return a
	}
	a.Command, a.Args = self, []string{"acp-native", a.Native}
	if a.Native == "codex" {
		a.GatewayEnv = map[string]string{"PADDOCK_CODEX_BASE_URL": "{gateway}/s/{session}/v1"}
	}
	return a
}
