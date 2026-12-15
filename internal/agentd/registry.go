package agentd

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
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
	// through npx (Pi's pi-acp): it must be on PATH as well.
	Needs string `json:"needs,omitempty"`
	// Native names Paddock's driver of the agent's own protocol
	// ("claude", "codex"), when there is one: its sessions run through it
	// (NativeAgent), and Command is the program itself, looked for on
	// PATH to say it is installed.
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
	// MinVersion is the oldest version of the program a session runs on
	// (agentcfg Agent.Min, else MinVersion); a launch on an older one is
	// refused.
	MinVersion string `json:"min_version,omitempty"`
}

// TUI says how to run an agent's own interface in a terminal
// (agentcfg.TUI).
type TUI = agentcfg.TUI

// Builtins are the agents Paddock knows how to launch: every program of
// agentcfg's catalog with an ACP command or a driver of Paddock's, as its
// Agent there says (its adapter or own ACP server, or Paddock's driver;
// modes, terminal interface). Any other ACP agent is added through
// agents.json with its command, args and icon key.
func Builtins() []Agent {
	var list []Agent
	for _, c := range agentcfg.Agents {
		if !c.Runs() {
			continue
		}
		a := Agent{ID: c.ID, Name: c.Name, Icon: c.Icon,
			GatewayEnv: agentcfg.Cap(c.ID).GatewayEnv, Install: c.InstallText(), Native: c.Native, TUI: c.TUI, Modes: c.Modes,
			NoMCP: c.NoMCP, NoAsk: c.NoAsk, GatewayOnly: c.GatewayOnly, SignIn: c.SignIn, Can: c.Can, MinVersion: cmp.Or(c.Min, c.MinVersion),
			Env: maps.Clone(c.ACPEnv)}
		if c.Native != "" {
			a.Command = c.Bin // run through `paddock acp-native` (NativeAgent)
		} else {
			a.Command, a.Args = c.ACP[0], append([]string(nil), c.ACP[1:]...)
		}
		if c.RunName != "" {
			a.Name = c.RunName
		}
		if c.ACPBin != "" {
			if p, err := exec.LookPath(c.ACPBin); err == nil {
				a.Command, a.Args = p, nil
			}
		}
		if !c.ACPBuiltin && c.Bin != "" && c.Bin != a.Command {
			a.Needs = c.Bin // the program under its adapter: claude, codex, pi under pi-acp
		}
		list = append(list, a)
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

// NativeAgent is how a session runs agent a through Paddock's driver of
// its own protocol: this executable with "acp-native <driver>", the
// agent's own CLI reached the same way it would be (PATH,
// CLAUDE_CODE_EXECUTABLE). An agent without one is a as it is.
func NativeAgent(a Agent, self string) Agent {
	if a.Native == "" || self == "" {
		return a
	}
	a.Command, a.Args = self, []string{"acp-native", a.Native}
	return a
}
