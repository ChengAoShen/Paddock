package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/claudeauth"
)

// AgentDefault is an agent program's defaults (internal/agentcfg
// Default): what a new session of it starts with unless the task says
// otherwise.
type AgentDefault struct {
	Model  string `json:"model,omitempty"`  // model id, provider/model or group/NAME
	Mode   string `json:"mode,omitempty"`   // permission or session mode
	Effort string `json:"effort,omitempty"` // reasoning effort
	// Direct runs the agent on its own sign-in, not through the gateway;
	// Pool through the gateway for its own vendor's models too. Neither:
	// the model decides (0.0.22: its own vendor's direct, the rest through
	// the gateway).
	Direct bool `json:"direct,omitempty"`
	Pool   bool `json:"pool,omitempty"`
	// Switch is no longer used (0.0.22); kept so saving the defaults
	// keeps what an older Hub wrote.
	Switch bool   `json:"switch,omitempty"`
	Device string `json:"device,omitempty"` // node; empty is the Hub

	// The working settings (agentcfg.Settings): where auto-compaction
	// starts, limits, more directories, instructions, the agent's own
	// options, extra environment and arguments. Which of them a program
	// takes is its Program.Tunable.
	Compact      *CompactDefault   `json:"compact,omitempty"`
	MaxTurns     int               `json:"max_turns,omitempty"`
	BudgetUSD    float64           `json:"budget_usd,omitempty"`
	Dirs         []string          `json:"dirs,omitempty"`
	Instructions string            `json:"instructions,omitempty"`
	Options      map[string]any    `json:"options,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Args         []string          `json:"args,omitempty"`

	// More of them, each for the programs whose Program.Tunable offers it:
	// Claude Code's output style, tools and hooks, Codex's sandbox network
	// access and approvals reviewer, Copilot's sandbox and AI-credit limit.
	OutputStyle       string   `json:"output_style,omitempty"`
	AllowedTools      []string `json:"allowed_tools,omitempty"`
	DisallowedTools   []string `json:"disallowed_tools,omitempty"`
	HooksOff          bool     `json:"hooks_off,omitempty"`
	NetworkAccess     *bool    `json:"network_access,omitempty"`
	ApprovalsReviewer string   `json:"approvals_reviewer,omitempty"`
	Sandbox           bool     `json:"sandbox,omitempty"`
	MaxAICredits      float64  `json:"max_ai_credits,omitempty"`
}

// CompactDefault says when the agent compacts its conversation by itself:
// Auto on or off (nil leaves the agent's own), At a fraction of the
// context window, Tokens a token count.
type CompactDefault struct {
	Auto   *bool   `json:"auto,omitempty"`
	At     float64 `json:"at,omitempty"`
	Tokens int64   `json:"tokens,omitempty"`
}

// AgentCaps says which working settings Paddock can give a program, and
// in which unit (agentcfg.Caps): the defaults editor offers only these.
type AgentCaps struct {
	// Compact is the threshold's unit: percent (of the window), tokens,
	// fraction (0-1), tokens_or_percent, or "" when it lives only in the
	// program's own settings.
	Compact       string `json:"compact,omitempty"`
	CompactToggle bool   `json:"compact_toggle,omitempty"`
	// CompactVia: the threshold is Paddock's, which runs this command
	// between turns (the program has none of its own).
	CompactVia   string   `json:"compact_via,omitempty"`
	MaxTurns     bool     `json:"max_turns,omitempty"`
	Budget       bool     `json:"budget,omitempty"`
	Dirs         bool     `json:"dirs,omitempty"`
	Instructions bool     `json:"instructions,omitempty"`
	WebSearch    bool     `json:"web_search,omitempty"`
	Efforts      []string `json:"efforts,omitempty"`

	OutputStyle       bool `json:"output_style,omitempty"`
	Tools             bool `json:"tools,omitempty"`
	HooksOff          bool `json:"hooks_off,omitempty"`
	NetworkAccess     bool `json:"network_access,omitempty"`
	ApprovalsReviewer bool `json:"approvals_reviewer,omitempty"`
	Sandbox           bool `json:"sandbox,omitempty"`
	MaxAICredits      bool `json:"max_ai_credits,omitempty"`
	// Unverified: set from the program's documentation; Paddock has not
	// run it to confirm. The editor tags the program's fields.
	Unverified bool `json:"unverified,omitempty"`
}

// AgentReported is what a program offered when a session of it last
// became ready: its own modes, models and config options (their choices,
// not a session's values), and the session capabilities it advertised.
type AgentReported struct {
	Modes        []ModeOption   `json:"modes,omitempty"`
	Models       []ModelOption  `json:"models,omitempty"`
	Options      []ConfigOption `json:"options,omitempty"`
	Capabilities []string       `json:"capabilities,omitempty"`
}

// Has reports whether the program advertised a session capability.
func (r *AgentReported) Has(capability string) bool {
	if r == nil {
		return false
	}
	for _, c := range r.Capabilities {
		if c == capability {
			return true
		}
	}
	return false
}

// ModelInfo is a model agents can ask for: the gateway's models and its
// groups.
type ModelInfo struct {
	ID    string `json:"id"`
	Icon  string `json:"icon,omitempty"`
	Group bool   `json:"group,omitempty"`
	// Automatic: one of the gateway's automatic groups; Hint says in a
	// line what it picks (English; the pages translate it).
	Automatic bool   `json:"automatic,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// AutomaticHints say what each automatic group picks.
var AutomaticHints = map[string]string{
	"group/auto":     "Picks a model by how hard the request is",
	"group/best":     "Always the strongest model you have",
	"group/balanced": "A capable model that spares the strongest",
	"group/fast":     "The quickest, cheapest model you have",
}

// IsAutomaticGroup says whether ref is one of the automatic groups.
func IsAutomaticGroup(ref string) bool { _, ok := AutomaticHints[ref]; return ok }

func (a *Agentd) Defaults(ctx context.Context) (map[string]AgentDefault, error) {
	out := map[string]AgentDefault{}
	return out, a.do(ctx, http.MethodGet, "/v1/defaults", nil, &out)
}

func (a *Agentd) SetDefault(ctx context.Context, agent string, d AgentDefault) error {
	return a.do(ctx, http.MethodPut, "/v1/defaults/"+url.PathEscape(agent), d, nil)
}

// Models lists the gateway's models (GET /v1/models, OpenAI's shape).
func (g *Gateway) Models(ctx context.Context) ([]string, error) {
	return g.modelsWithin(ctx, 3*time.Second)
}

func (g *Gateway) modelsWithin(ctx context.Context, d time.Duration) ([]string, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := getJSONWithin(ctx, d, g.HTTP, strings.TrimRight(g.Base, "/")+"/v1/models", &out); err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range out.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

// ModelList merges model ids and group names into the picker's list.
func ModelList(ids []string, groups []Group) []ModelInfo {
	seen := map[string]bool{}
	var out []ModelInfo
	// The automatic groups first, then the others.
	for _, auto := range []bool{true, false} {
		for _, g := range groups {
			id := "group/" + g.ID
			if g.Automatic != auto || seen[id] {
				continue
			}
			seen[id] = true
			mi := ModelInfo{ID: id, Group: true, Automatic: g.Automatic}
			if g.Automatic {
				mi.Hint = AutomaticHints[id]
			}
			out = append(out, mi)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ModelInfo{ID: id, Icon: IconFor(id), Group: strings.HasPrefix(id, "group/")})
	}
	return out
}

// PoolModelsFor is the quota pool's models a session of program can run,
// reaching its models through the pool (pooled: not direct, not held to
// its vendor's own accounts): every one for Claude Code and Codex, which
// take any at launch (agentcfg.TakesPoolModels); for any other agent only
// the one its own config is wired to (its default model), the others
// being no model of its. None for a session that is not pooled.
func PoolModelsFor(w *Workspace, program string, pooled bool) []ModelInfo {
	if w == nil || !pooled {
		return nil
	}
	if agentcfg.TakesPoolModels(program) {
		return w.Models
	}
	wired := w.Defaults[program].Model
	for _, m := range w.Models {
		if m.ID == wired {
			return []ModelInfo{m}
		}
	}
	return nil
}

// PoolModelInPlace reports whether session a, running, switches to any of
// the pool's models in place: Claude Code and Codex through the pool
// (Paddock's drivers of them take any model mid-session; agentd's
// modelRow).
func PoolModelInPlace(a Agent) bool {
	if a.Direct || a.Only != "" {
		return false
	}
	return agentcfg.SwitchesInPlace(a.Program)
}

// RoutesByModel reports whether program's sessions always go through the
// quota pool, whatever model they pick (0.0.23): Claude Code and Codex.
// (The name is 0.0.22's, when the model decided the way.)
func RoutesByModel(program string) bool {
	return agentcfg.AlwaysPool(program) // Claude Code and Codex (0.0.23)
}

// Borrowed reports whether model, asked of program, is reached through the
// gateway: another vendor's model or a group (agentcfg.Borrowed).
func Borrowed(program, model string) bool { return agentcfg.Borrowed(program, model) }

// RouteMoves reports whether choosing model moves session a between direct
// and the gateway, the conversation kept (agentd's routeChange): a direct
// session given another vendor's model, one through the gateway given its
// program's own.
func RouteMoves(a Agent, model string) bool {
	if !RoutesByModel(a.Program) || a.Device != "" && a.Offline {
		return false
	}
	if a.Direct {
		return agentcfg.Borrowed(a.Program, model)
	}
	return agentcfg.OwnRef(a.Program, model)
}

// PoolRef reports whether model, asked of program, is one only the quota
// pool serves (agentcfg.PoolRef: a provider/model or group/NAME asked of
// a program whose own sign-in knows bare model ids). The pickers and
// labels ask this, never the look of the model's name.
func PoolRef(program, model string) bool { return agentcfg.PoolRef(program, model) }

// Experimental reports whether program's approvals are yet to be run end
// to end through the gateway (agentcfg.Experimental): every program but
// Claude Code, Codex and Antigravity CLI. The program lists say so.
func Experimental(program string) bool { return agentcfg.Experimental(program) }

// SameModelRow is the session's own row that is the very model ref, one
// of the pool's Claude models, names (Claude Code's opus row, "Opus 5.5",
// for claude/claude-opus-5-5): one choice in the model menu, not two
// (agentcfg.SameModelRow).
func SameModelRow(models []ModelOption, ref string) (string, bool) {
	rows := make([]agentcfg.Row, len(models))
	for i, m := range models {
		rows[i] = agentcfg.Row{Value: m.Value, Name: m.Name}
	}
	return agentcfg.SameModelRow(rows, ref)
}

// ModelLabel is a session's model as people read it, apart from the
// program that runs it: its own row's name ("Opus 5.5"), the row of the
// same model for a pool ref, else the model without the pool's vendor
// ("gpt-5.6-luna" for codex/gpt-5.6-luna, which Claude Code may run: the
// vendor's name read as the program). "" for none.
func ModelLabel(models []ModelOption, model string) string {
	if model == "" {
		return ""
	}
	if row, ok := SameModelRow(models, model); ok {
		model = row
	}
	for _, m := range models {
		if m.Value == model && m.Name != "" && m.Name != m.Value {
			return m.Name
		}
	}
	if p, id, ok := strings.Cut(model, "/"); ok && p != "group" && id != "" {
		return id
	}
	return model
}

// ModelRowFor is the row among a session's models that runs ref, one of
// the pool's models (agentcfg.ModelRowFor: Codex's gpt-6-luna for
// codex/gpt-6-luna), which agentd sets for it in place.
func ModelRowFor(models []ModelOption, ref string) (string, bool) {
	values := make([]string, len(models))
	for i, m := range models {
		values[i] = m.Value
	}
	return agentcfg.ModelRowFor(values, ref)
}

// RunnableModels is every model a new session of program can run, for the
// pickers that start one (a new task, the agent's defaults, a split's
// lines): the models the program reported when it last ran, then the
// pool's that it takes (PoolModelsFor). A pool model asked of Claude Code
// or Codex takes the session through the pool; any other program goes the
// way its defaults say.
func RunnableModels(w *Workspace, program string) []ModelInfo {
	if w == nil {
		return nil
	}
	var out []ModelInfo
	seen := map[string]bool{}
	add := func(m ModelInfo) {
		if m.ID != "" && !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, m)
		}
	}
	for _, m := range OwnModels(w, program) {
		add(m)
	}
	pooled := agentcfg.TakesPoolModels(program) || !w.Defaults[program].Direct
	for _, m := range PoolModelsFor(w, program, pooled) {
		add(m)
	}
	return out
}

// OwnModels lists native models for a direct default, using the known
// catalogue until the program reports its own models.
func OwnModels(w *Workspace, program string) []ModelInfo {
	if w == nil {
		return nil
	}
	var out []ModelInfo
	for _, p := range w.Programs {
		if p.ID != program {
			continue
		}
		if p.Reported != nil {
			for _, m := range p.Reported.Models {
				if m.Value != "" {
					out = append(out, ModelInfo{ID: m.Value, Icon: p.Icon})
				}
			}
		}
		if len(out) == 0 && program == "claude" {
			for _, id := range claudeauth.DefaultModels {
				out = append(out, ModelInfo{ID: id, Icon: p.Icon})
			}
		}
		break
	}
	return out
}

// OwnModel is model as program's own sign-in names it (agentcfg.OwnModel):
// claude/claude-opus-5-5 is Claude Code's claude-opus-5-5; a group or
// another vendor's model "" (the program's own default).
func OwnModel(program, model string) string { return agentcfg.OwnModel(program, model) }

func (l *Live) SetDefault(ctx context.Context, agent string, d AgentDefault) error {
	err := l.agentd.SetDefault(ctx, agent, d)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
	}
	return err
}

func getJSON(ctx context.Context, c *http.Client, u string, out any) error {
	return getJSONWithin(ctx, 3*time.Second, c, u, out)
}

func getJSONWithin(ctx context.Context, d time.Duration, c *http.Client, u string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	res, err := httpClient(c).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
