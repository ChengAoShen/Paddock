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
	// Vendor is the kind of provider of the program's own subscription
	// (claude, codex, antigravity): its own models are that provider's in
	// the pool (claude/claude-opus-5-5), and run direct. "" for a program
	// that has none.
	Vendor string

	// Via is how the program is given the gateway (ViaLaunch, ViaConfig);
	// "" when Paddock knows no way.
	Via string
	// GatewayEnv are the variables a pool session is started with. In the
	// values "{gateway}" is the gateway's URL, "{session}" the Paddock
	// session id, "{key}" the gateway's token and "{as}" the path that
	// names the session's pool model to the gateway (RoutePath), for a
	// program that cannot be told a model that is not its own.
	GatewayEnv map[string]string
	// GatewayArgs are added to the program's arguments for a pool session
	// (the same placeholders, and "{model}"), before its own.
	GatewayArgs []string
	// Isolation says where a session's overrides go so the user's global
	// config is never written: "settings" (a --settings object given at
	// launch), "config-keys" (-c key=value / CODEX_CONFIG), "env" (the
	// environment alone), "" (none: the program's config decides).
	Isolation string
	// GatewayAuth is the ACP sign-in method a pool session answers the
	// program's "authentication required" with (the key of GatewayEnv,
	// not the user's own sign-in); "" when the program asks for none.
	GatewayAuth string
	// Experimental: nobody has run the program's approvals end to end
	// through the gateway yet (the matrix of internal/agentd covers
	// Claude Code, Codex and Antigravity CLI); the lists say so.
	Experimental bool

	// CancelUsageTotal: the usage the program ends a cancelled turn with
	// is the whole conversation's so far, not the turn's, and is not
	// recorded as the turn's (Copilot CLI).
	CancelUsageTotal bool

	// Switch says how a pool session is put on another pool model:
	// SwitchInPlace or SwitchHandoff (the default).
	Switch string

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
		PoolModels: true, Vendor: "claude", Via: ViaLaunch,
		GatewayEnv: map[string]string{
			"ANTHROPIC_BASE_URL":       "{gateway}",
			"ANTHROPIC_CUSTOM_HEADERS": "x-paddock-session: {session}",
			// The gateway answers once the model begins: a conversation told
			// again in full, or a long one compacted, may take past the 5
			// minutes after which Claude Code gives up and sends it all again.
			"CLAUDE_STREAM_IDLE_TIMEOUT_MS": "900000",
		},
		Isolation: "settings", WireDirect: true, Shell: claudeShell,
		// Claude Code's own /model takes any of the pool's by name.
		Switch:      SwitchInPlace,
		DirectStrip: []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_CUSTOM_HEADERS", "CLAUDE_STREAM_IDLE_TIMEOUT_MS"},
		PoolStrip:   ClaudeCloudSwitches,
	},
	{
		ID:         "codex",
		PoolModels: true, Vendor: "codex", Via: ViaLaunch,
		// Codex takes no extra header: the base URL carries the session.
		// Paddock's driver of it gives the URL to Codex's built-in
		// provider (internal/native/codex).
		GatewayEnv: map[string]string{"PADDOCK_CODEX_BASE_URL": "{gateway}/s/{session}/v1"},
		Isolation:  "config-keys", Shell: codexShell,
		// Paddock's driver takes any model mid-session.
		Switch:      SwitchInPlace,
		DirectStrip: []string{"OPENAI_BASE_URL", "CODEX_CONFIG", "PADDOCK_CODEX_BASE_URL"},
	},
	{
		ID: "antigravity", Aliases: []string{"agy", "antigravity-cli"},
		// agy (1.5.25, 1.5.29) asks <base>/v1beta/models/<its own model>
		// with the key of its environment once --settings names the
		// provider "gemini" and ACP signs in with "gemini-api-key". It
		// keeps naming its own models (a side request on its small one
		// too), so the pool model goes in the base's path ({as}) and the
		// gateway runs every request of the session on it.
		PoolModels: true, Vendor: "antigravity", Via: ViaLaunch,
		GatewayEnv: map[string]string{
			"GOOGLE_GEMINI_BASE_URL": "{gateway}/s/{session}{as}",
			"GEMINI_API_KEY":         "{key}",
		},
		GatewayArgs: agyGatewayArgs,
		GatewayAuth: "gemini-api-key", Isolation: "settings",
		// The model is in the base URL the process was started with.
		Switch:      SwitchHandoff,
		DirectStrip: []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"},
	},
	{ID: "gemini", Names: []string{"gemini-cli"}, Via: ViaConfig, Experimental: true,
		DirectStrip: []string{"GOOGLE_GEMINI_BASE_URL", "GEMINI_API_KEY"}},
	{ID: "qwen", Names: []string{"qwen-code"}, Via: ViaConfig, Experimental: true},
	{ID: "kimi", Names: []string{"kimi-code", "kimi-cli"}, Via: ViaConfig, Experimental: true},
	{ID: "copilot", Names: []string{"copilot-cli", "gh-copilot"}, Via: ViaConfig, Experimental: true, CancelUsageTotal: true},
	{ID: "droid", Names: []string{"factory", "factory-droid"}, Via: ViaConfig, Experimental: true},
	{ID: "dsh", Names: []string{"deepseek", "deepseek-harness"}, Experimental: true},
	{ID: "mcode", Names: []string{"minimax", "minimax-code"}, Experimental: true},
}

// Experimental reports whether program's approvals are yet to be run end
// to end through the gateway: every program but the three the matrix
// covers, with a row here or without.
func Experimental(program string) bool { return Cap(program).Experimental }

// RoutePath is "{as}" for a session of program on model: "/as/<model>"
// when the gateway is to run the session's requests on that pool model
// whatever model the program names, "" otherwise.
func RoutePath(program, model string) string {
	if !RouteCarriesModel(program) || !PoolRef(program, model) {
		return ""
	}
	// What `paddock use` wrote to agy's own config names the pool's
	// models under "paddock/".
	return "/as/" + strings.TrimPrefix(model, ours+"/")
}

// RouteCarriesModel reports whether program's pool model goes in the
// gateway URL it is started with, not in a model setting of its own.
func RouteCarriesModel(program string) bool {
	for _, v := range Cap(program).GatewayEnv {
		if strings.Contains(v, "{as}") {
			return true
		}
	}
	return false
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
	c := Capability{ID: id, Experimental: true}
	if a := Find(id); a != nil && a.Wireable() {
		c.Via = ViaConfig
	}
	return c.filled()
}

func (c Capability) filled() Capability {
	if c.Switch == "" {
		c.Switch = SwitchHandoff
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

// Vendor is the kind of provider of program's own subscription; "" for
// none.
func Vendor(program string) string { return Cap(program).Vendor }

// OwnRef reports whether model, a pool ref, is one of program's own
// vendor's models (claude/claude-opus-5-5 for Claude Code, codex/... for
// Codex): the program's own sign-in runs it, direct.
func OwnRef(program, model string) bool {
	v := Vendor(program)
	return v != "" && PoolRef(program, model) && strings.HasPrefix(model, v+"/") && !strings.Contains(strings.TrimPrefix(model, v+"/"), "/")
}

// Borrowed reports whether model, asked of program, can only be run
// through the gateway: another vendor's model, or a group (auto, best…).
// The model chosen decides the way (0.0.22): the program's own models go
// direct, the rest through the gateway.
func Borrowed(program, model string) bool {
	return PoolRef(program, model) && !OwnRef(program, model)
}

// LaunchWired reports whether Paddock gives program the gateway when it
// starts a session: its config files need no change.
func LaunchWired(program string) bool { return Cap(program).Via == ViaLaunch }

// AlwaysPool reports whether every session of program goes through the
// quota pool (0.0.23): Claude Code and Codex. Antigravity, launch-wired
// too, runs on its own sign-in like any other program unless the person
// puts it on the pool (PLAN-0.0.23 一.1, owner 2026-12-17).
func AlwaysPool(program string) bool {
	v := Vendor(program)
	return LaunchWired(program) && (v == "claude" || v == "codex")
}

// SwitchesInPlace reports whether a pool session of program takes
// another of the pool's models in place; otherwise the conversation is
// handed to a new session.
func SwitchesInPlace(program string) bool {
	c := Cap(program)
	return c.PoolModels && c.Switch == SwitchInPlace
}

// GatewayEnvFor is the environment a pool session of program is started
// with: the row's GatewayEnv with gateway, session and the model's route
// filled in. nil for a program not given the gateway at launch.
func GatewayEnvFor(program, gateway, session, model string) map[string]string {
	c := Cap(program)
	if len(c.GatewayEnv) == 0 {
		return nil
	}
	out := make(map[string]string, len(c.GatewayEnv))
	for k, v := range c.GatewayEnv {
		out[k] = strings.ReplaceAll(fillGateway(v, gateway, session), "{as}", RoutePath(program, model))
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
