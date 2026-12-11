package agentcfg

import (
	"sort"
	"strings"
)

// The one table of what each program can do about models and the gateway.
// Every layer above (agentd's launch and setup, the app's pickers, the
// `paddock` commands) reads it and decides nothing about a program by
// its name or by the look of a model's name.

// How a program is given the gateway.
const (
	// ViaLaunch: Paddock gives the gateway when it starts a session
	// (environment, arguments), per session, and the program's own config
	// files stay as the user has them.
	ViaLaunch = "launch"
	// ViaConfig: the program reads its endpoint only from its own config,
	// which `paddock use` (the Agent programs page) points at the gateway,
	// backed up first, and `paddock restore` puts back.
	ViaConfig = "config"
)

// How a running session is put on another of the pool's models.
const (
	// SwitchInPlace: the running session takes it and goes on.
	SwitchInPlace = "inplace"
	// SwitchHandoff: a new session is started on it and given the
	// conversation; the old one stops.
	SwitchHandoff = "handoff"
)

// Capability is one program's row.
type Capability struct {
	// ID is the one id the program goes by everywhere (catalog, registry,
	// stored sessions and defaults); Aliases are the other ids older data
	// and other lists carry for it, made ID wherever an id is taken
	// (CanonicalID); Names are more names people type (`paddock use cc`),
	// which only Find takes.
	ID      string
	Aliases []string
	Names   []string

	// PoolModels: a session of the program can be started on any of the
	// quota pool's models (provider/model, group/NAME), which its own
	// sign-in does not know. Without it the program names its own models
	// and reaches the pool on the one model its config is wired to.
	PoolModels bool
	// SwitchKind is the kind of provider whose signed-in accounts the
	// gateway can move a direct session between; "" when it cannot.
	SwitchKind string

	// Via is how the program is given the gateway (ViaLaunch, ViaConfig);
	// "" when Paddock knows no way.
	Via string
	// GatewayEnv are the variables a pool session is started with. In the
	// values "{gateway}" is the gateway's URL, "{session}" the Paddock
	// session id and "{key}" the gateway's token.
	GatewayEnv map[string]string
	// GatewayArgs are added to the program's arguments for a pool session
	// (the same placeholders, and "{model}"), before its own.
	GatewayArgs []string
	// Isolation says where a session's overrides go so the user's global
	// config is never written: "settings" (a --settings object given at
	// launch), "config-keys" (-c key=value / CODEX_CONFIG), "env" (the
	// environment alone), "" (none: the program's config decides).
	Isolation string

	// SwitchNative and SwitchAdapter say how a pool session is put on
	// another pool model, through the built-in driver and through the
	// program's ACP adapter (or its own ACP server).
	SwitchNative  string
	SwitchAdapter string

	// WireDirect: the program's wiring (`paddock use --direct`) can also
	// name a model on its own endpoint, off the gateway.
	WireDirect bool
	// Shell prints what points the program at the gateway at base from a
	// shell (`paddock env`), on model when one is given; nil for a
	// program whose LaunchEnv says it all, or that reads only its config.
	Shell func(base, model string) []string `json:"-"`

	// DirectStrip are the inherited variables that can point the program
	// at Paddock's gateway: a direct session must not see one that does.
	DirectStrip []string
	// PoolStrip are the inherited variables that send the program past
	// any base URL: a pool session must not see them.
	PoolStrip []string
}

// ClaudeCloudSwitches send Claude Code's requests to a cloud's endpoint in
// place of ANTHROPIC_BASE_URL (the list Magpie keeps, agentenv).
var ClaudeCloudSwitches = []string{
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
	"CLAUDE_CODE_USE_ANTHROPIC_AWS", "CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD", "CLAUDE_CODE_USE_MANTLE",
}

// GatewayKey is the token programs send the gateway.
const GatewayKey = "paddock"

// Capabilities is the table, one row a program. A program of the catalog
// without a row here has the row of rowFor: its own models, the gateway
// through its config when it has a wiring.
var Capabilities = []Capability{
	{
		ID: "claude", Names: []string{"claude-code", "cc"},
		PoolModels: true, SwitchKind: "claude", Via: ViaLaunch,
		GatewayEnv: map[string]string{
			"ANTHROPIC_BASE_URL":       "{gateway}",
			"ANTHROPIC_CUSTOM_HEADERS": "x-paddock-session: {session}",
		},
		Isolation: "settings", WireDirect: true, Shell: claudeShell,
		// Claude Code's own /model takes any of the pool's by name.
		SwitchNative: SwitchInPlace, SwitchAdapter: SwitchInPlace,
		DirectStrip: []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_CUSTOM_HEADERS"},
		PoolStrip:   ClaudeCloudSwitches,
	},
	{
		ID:         "codex",
		PoolModels: true, SwitchKind: "codex", Via: ViaLaunch,
		// Codex takes no extra header: the base URL carries the session.
		GatewayEnv: map[string]string{"CODEX_CONFIG": `{"openai_base_url":"{gateway}/s/{session}/v1"}`},
		Isolation:  "config-keys", Shell: codexShell,
		// The adapter runs only its own rows: a pool model none of them
		// runs goes to a new session.
		SwitchNative: SwitchInPlace, SwitchAdapter: SwitchHandoff,
		DirectStrip: []string{"OPENAI_BASE_URL", "CODEX_CONFIG", "PADDOCK_CODEX_BASE_URL"},
	},
	{
		ID: "antigravity", Aliases: []string{"agy", "antigravity-cli"},
		Via: ViaConfig, Isolation: "env",
		SwitchNative: SwitchHandoff, SwitchAdapter: SwitchHandoff,
		DirectStrip: []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"},
	},
	{ID: "gemini", Names: []string{"gemini-cli"}, Via: ViaConfig,
		DirectStrip: []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"}},
	{ID: "qwen", Names: []string{"qwen-code"}, Via: ViaConfig},
	{ID: "kimi", Names: []string{"kimi-code", "kimi-cli"}, Via: ViaConfig},
	{ID: "copilot", Names: []string{"copilot-cli", "gh-copilot"}, Via: ViaConfig},
	{ID: "droid", Names: []string{"factory", "factory-droid"}, Via: ViaConfig},
	{ID: "dsh", Names: []string{"deepseek", "deepseek-harness"}},
	{ID: "mcode", Names: []string{"minimax", "minimax-code"}},
}

// CanonicalID is the one id a program goes by: an alias ("agy",
// "claude-code") becomes its row's id, any other id stays as it is.
func CanonicalID(id string) string {
	for i := range Capabilities {
		if Capabilities[i].ID == id {
			return id
		}
		for _, a := range Capabilities[i].Aliases {
			if a == id {
				return Capabilities[i].ID
			}
		}
	}
	return id
}

// namedID is CanonicalID that takes the names people type too.
func namedID(id string) string {
	for i := range Capabilities {
		for _, n := range Capabilities[i].Names {
			if n == id {
				return Capabilities[i].ID
			}
		}
	}
	return CanonicalID(id)
}

// Cap is program's row (by its id or an alias). A program without one
// gets the common row: its own models, a handoff to change to another of
// the pool's, the gateway through its config when the catalog has a
// wiring for it.
func Cap(program string) Capability {
	id := CanonicalID(program)
	for _, c := range Capabilities {
		if c.ID == id {
			return c.filled()
		}
	}
	c := Capability{ID: id}
	if a := Find(id); a != nil && a.Wireable() {
		c.Via = ViaConfig
	}
	return c.filled()
}

func (c Capability) filled() Capability {
	if c.SwitchNative == "" {
		c.SwitchNative = SwitchHandoff
	}
	if c.SwitchAdapter == "" {
		c.SwitchAdapter = SwitchHandoff
	}
	return c
}

// TakesPoolModels reports whether program can be started on any of the
// quota pool's models, through either driver. Any other program reaches
// the pool through its own config, wired to one model of it (Use), and
// names its models itself.
func TakesPoolModels(program string) bool { return Cap(program).PoolModels }

// PoolRef reports whether model, asked of program, is one only the quota
// pool serves (provider/model, group/NAME): the program's own sign-in
// knows bare model ids, so only the pool runs a ref. Always false for a
// program that names its own models, with a slash or without.
func PoolRef(program, model string) bool {
	return Cap(program).PoolModels && isRef(model)
}

// isRef: model has the shape of a pool ref. The one place that looks.
func isRef(model string) bool { return strings.Contains(model, "/") }

// SwitchKind is the kind of provider whose accounts the gateway can move
// a direct session of program between; "" when it cannot.
func SwitchKind(program string) string { return Cap(program).SwitchKind }

// LaunchWired reports whether Paddock gives program the gateway when it
// starts a session: its config files need no change.
func LaunchWired(program string) bool { return Cap(program).Via == ViaLaunch }

// SwitchInPlaceBy reports whether a pool session of program through
// driver ("native" for a built-in one) takes another of the pool's models
// in place; otherwise the conversation is handed to a new session.
func SwitchInPlaceBy(program, driver string) bool {
	c := Cap(program)
	if !c.PoolModels {
		return false
	}
	if driver == "native" {
		return c.SwitchNative == SwitchInPlace
	}
	return c.SwitchAdapter == SwitchInPlace
}

// GatewayEnvFor is the environment a pool session of program is started
// with: the row's GatewayEnv with gateway and session filled in. nil for
// a program not given the gateway at launch.
func GatewayEnvFor(program, gateway, session string) map[string]string {
	c := Cap(program)
	if len(c.GatewayEnv) == 0 {
		return nil
	}
	out := make(map[string]string, len(c.GatewayEnv))
	for k, v := range c.GatewayEnv {
		out[k] = fillGateway(v, gateway, session)
	}
	return out
}

// GatewayArgsFor is the row's GatewayArgs filled in the same way.
func GatewayArgsFor(program, gateway, session, model string) []string {
	c := Cap(program)
	out := make([]string, 0, len(c.GatewayArgs))
	for _, a := range c.GatewayArgs {
		out = append(out, strings.ReplaceAll(fillGateway(a, gateway, session), "{model}", model))
	}
	return out
}

func fillGateway(v, gateway, session string) string {
	return strings.NewReplacer("{gateway}", gateway, "{session}", session, "{key}", GatewayKey).Replace(v)
}

// GatewayVars are all the variables that can point some program at
// Paddock's gateway (every row's DirectStrip), sorted.
func GatewayVars() []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range Capabilities {
		for _, v := range c.DirectStrip {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	sort.Strings(out)
	return out
}

// ShellLines is what `paddock env PROGRAM [MODEL]` prints: shell lines
// that point program at the gateway at base. ok is false for a program
// that takes the gateway only from its config (`paddock use`).
func ShellLines(program, base, model string) (lines []string, ok bool) {
	a := Find(program)
	if a != nil {
		program = a.ID
	}
	c := Cap(program)
	if c.Shell != nil {
		return c.Shell(base, model), true
	}
	if a == nil || a.LaunchEnv == nil {
		return nil, false
	}
	for _, kv := range a.LaunchEnv(Target{Model: model, Gateway: true, Base: base, Key: GatewayKey}) {
		lines = append(lines, "export "+kv)
	}
	if c.Via == ViaConfig {
		lines = append(lines, "# "+a.Name+" also needs its config wired: paddock use "+c.ID+" MODEL")
	}
	return lines, true
}

func claudeShell(base, model string) []string {
	out := []string{"export ANTHROPIC_BASE_URL=" + base, "export ANTHROPIC_AUTH_TOKEN=" + GatewayKey}
	if model == "" {
		return append(out, "# With no model, Claude Code keeps its own sign-in; the gateway passes it through.",
			"unset ANTHROPIC_AUTH_TOKEN")
	}
	for _, k := range claudeModelEnv {
		out = append(out, "export "+k+"="+model)
	}
	return out
}

func codexShell(base, _ string) []string {
	return []string{
		"# Signed in to ChatGPT: keep the sign-in, route through the gateway",
		"#   codex -c openai_base_url=" + base + "/v1",
		"# Any other model (e.g. copilot/claude-sonnet-5.5, group/coding):",
		`#   codex -c model_provider=paddock -c model='"group/coding"' \`,
		`#     -c 'model_providers.paddock={name="paddock",base_url="` + base + `/v1",wire_api="responses",experimental_bearer_token="` + GatewayKey + `"}'`,
	}
}

// GatewayArgsIf is GatewayArgsFor for a session given gateway, nil for a
// direct one (gateway "").
func GatewayArgsIf(program, gateway, session, model string) []string {
	if gateway == "" {
		return nil
	}
	return GatewayArgsFor(program, gateway, session, model)
}
