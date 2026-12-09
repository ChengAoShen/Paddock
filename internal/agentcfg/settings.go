package agentcfg

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Settings are an agent's working settings beyond its model, mode and
// effort: where auto-compaction starts, how far a run may go, what else
// it may read, what it is told, and whatever of its own options, extra
// environment and arguments the user gives it. Each program takes them
// its own way (Apply); what a program has no way to take is left out and
// said (Launch.Skipped).
type Settings struct {
	Compact *Compact `json:"compact,omitempty"`
	// MaxTurns limits the agent's turns in one run and BudgetUSD its
	// spend; 0 is no limit of Paddock's.
	MaxTurns  int     `json:"max_turns,omitempty"`
	BudgetUSD float64 `json:"budget_usd,omitempty"`
	// Dirs are more directories the agent may work in, on the machine it
	// runs on (absolute paths).
	Dirs []string `json:"dirs,omitempty"`
	// Instructions are added to the agent's own system prompt.
	Instructions string `json:"instructions,omitempty"`
	// Options are the agent's own config options (as it reports them, by
	// id) set once a session has started: a select's value id, a
	// boolean's bool.
	Options map[string]any `json:"options,omitempty"`
	// Env and Args are added to the agent's environment and command line
	// as they are: the way to reach what Paddock has no field for.
	Env  map[string]string `json:"env,omitempty"`
	Args []string          `json:"args,omitempty"`

	// OutputStyle is Claude Code's outputStyle (Default, Proactive,
	// Concise, Explanatory, Learning or a style of the user's own).
	OutputStyle string `json:"output_style,omitempty"`
	// AllowedTools and DisallowedTools are permission rules in the
	// program's own syntax (Bash(git diff:*), WebSearch): tools that run
	// without asking and tools that are refused. Claude Code and Copilot.
	AllowedTools    []string `json:"allowed_tools,omitempty"`
	DisallowedTools []string `json:"disallowed_tools,omitempty"`
	// HooksOff turns off the user's own Claude Code hooks (and its custom
	// status line); without it they run as in the user's terminal.
	HooksOff bool `json:"hooks_off,omitempty"`
	// NetworkAccess is Codex's sandbox_workspace_write.network_access;
	// ApprovalsReviewer its approvals_reviewer (user, auto_review).
	NetworkAccess     *bool  `json:"network_access,omitempty"`
	ApprovalsReviewer string `json:"approvals_reviewer,omitempty"`
	// Sandbox turns on Copilot's OS-level shell sandbox (--sandbox) and
	// MaxAICredits its soft limit of AI credits per response
	// (--max-ai-credits); 0 is none.
	Sandbox      bool    `json:"sandbox,omitempty"`
	MaxAICredits float64 `json:"max_ai_credits,omitempty"`
}

// Compact says when the agent compacts its conversation by itself.
type Compact struct {
	// Auto turns auto-compaction on or off; nil leaves the agent's own.
	Auto *bool `json:"auto,omitempty"`
	// At is the fraction of the context window at which it starts (0.8 is
	// 80%), for programs that take a share; Tokens a token count, for
	// programs that take one. 0 leaves the agent's own.
	At     float64 `json:"at,omitempty"`
	Tokens int64   `json:"tokens,omitempty"`
}

// IsZero reports whether c sets nothing.
func (c *Compact) IsZero() bool {
	return c == nil || (c.Auto == nil && c.At == 0 && c.Tokens == 0)
}

// IsZero reports whether s sets nothing.
func (s Settings) IsZero() bool {
	return s.Compact.IsZero() && s.MaxTurns == 0 && s.BudgetUSD == 0 && len(s.Dirs) == 0 && s.Instructions == "" &&
		len(s.Options) == 0 && len(s.Env) == 0 && len(s.Args) == 0 && s.OutputStyle == "" && len(s.AllowedTools) == 0 &&
		len(s.DisallowedTools) == 0 && !s.HooksOff && s.NetworkAccess == nil && s.ApprovalsReviewer == "" && !s.Sandbox && s.MaxAICredits == 0
}

// Launch is what a program's settings come to when a session of it
// starts: more environment, more arguments, more of session/new, and the
// config options to set once the session is open.
type Launch struct {
	Env  map[string]string
	Args []string
	// JSONEnv are environment variables holding a JSON object, to merge
	// into the value the variable already has (Codex's CODEX_CONFIG also
	// carries the gateway's address).
	JSONEnv map[string]map[string]any
	// Dirs go as session/new's additionalDirectories and Prompt as its
	// systemPrompt (appended), to agents that advertise the capability.
	// PromptMeta is the _meta to send instead to an agent that does not
	// advertise systemPrompt but takes the prompt there.
	Dirs       []string
	Prompt     string
	PromptMeta map[string]any
	// Meta is session/new's (and session/load's) _meta.
	Meta map[string]any
	// Options are config options to set after the session opens.
	Options map[string]any
	// OwnModel: Meta carries the model and the effort (a built-in
	// driver), so they are not set again once the session is open.
	// OwnEffort: the effort went on the command line (Copilot), so an
	// agent without an effort option is no failure.
	OwnModel  bool
	OwnEffort bool
	// LaunchModel: the model went with the launch (the Claude adapter's
	// SDK option, Codex's config): one of the quota pool's, which the
	// agent's own model rows do not list. It is not chosen again among
	// them once the session is open.
	LaunchModel bool
	// Skipped names the settings this program has no way to take.
	Skipped []string
}

// Caps says which settings a program takes, for the defaults editor: a
// setting with no confirmed way in is not offered.
type Caps struct {
	// Compact is the unit of the auto-compact threshold: "percent" (a
	// share of the window: Claude Code), "tokens" (Codex), "fraction"
	// (0-1: Goose), "tokens_or_percent" (Antigravity), or "" when Paddock
	// cannot set it (it lives in the program's own settings).
	Compact string `json:"compact,omitempty"`
	// CompactToggle: auto-compaction can be turned off and on.
	CompactToggle bool `json:"compact_toggle,omitempty"`
	// CompactVia, with Compact "percent": the threshold is Paddock's, not
	// the program's: Paddock runs this command (compact, compress...)
	// between turns once the context is that full (NativeCompact false,
	// and the program's sessions have listed such a command).
	CompactVia string `json:"compact_via,omitempty"`
	MaxTurns   bool   `json:"max_turns,omitempty"`
	Budget     bool   `json:"budget,omitempty"`
	// Dirs and Instructions: taken by the program itself; any other ACP
	// agent takes them when it advertises additionalDirectories or
	// systemPrompt.
	Dirs         bool `json:"dirs,omitempty"`
	Instructions bool `json:"instructions,omitempty"`
	// WebSearch: Codex's web_search (disabled, cached, live), kept in
	// Options["web_search"].
	WebSearch bool `json:"web_search,omitempty"`
	// Efforts are the effort levels a program takes at launch only
	// (Copilot's --effort), for a program that reports no effort option.
	Efforts []string `json:"efforts,omitempty"`
	// OutputStyle, Tools (allowed and disallowed), HooksOff (Claude Code);
	// NetworkAccess, ApprovalsReviewer (Codex); Sandbox, MaxAICredits
	// (Copilot).
	OutputStyle       bool `json:"output_style,omitempty"`
	Tools             bool `json:"tools,omitempty"`
	HooksOff          bool `json:"hooks_off,omitempty"`
	NetworkAccess     bool `json:"network_access,omitempty"`
	ApprovalsReviewer bool `json:"approvals_reviewer,omitempty"`
	Sandbox           bool `json:"sandbox,omitempty"`
	MaxAICredits      bool `json:"max_ai_credits,omitempty"`
	// Unverified: the mappings come from the program's documentation;
	// Paddock has not run the program to see them work. The editor says so
	// beside each of its fields.
	Unverified bool `json:"unverified,omitempty"`
}

// NativeCompact reports whether program has a mechanism of its own that
// Apply sets for the auto-compact threshold (an environment variable or a
// config key). For any other program Paddock watches the session's context
// itself and runs the agent's compact command between turns (agentd's
// autoCompact), so that a native one is never doubled.
func NativeCompact(program string) bool {
	switch program {
	case "claude", "codex", "goose", "antigravity", "agy":
		return true
	}
	return false
}

// compactNames are the commands that compact an agent's context, in the
// order they are preferred.
var compactNames = []string{"compact", "compress", "summarize"}

// CompactCommand is the name (without the slash) of the command among
// names that compacts the agent's context, or "".
func CompactCommand(names []string) string {
	for _, want := range compactNames {
		for _, n := range names {
			if strings.TrimPrefix(n, "/") == want {
				return want
			}
		}
	}
	return ""
}

// Supports says which settings program takes through driver ("" its ACP
// command, "native" Paddock's built-in driver). program is agentd's id.
// Claude Code and Codex were seen to work against the program itself, both
// ways. Goose, Antigravity and Copilot are mapped from their documentation
// only (Unverified): the editor offers their settings with that said.
func Supports(program, driver string) Caps {
	switch program {
	case "claude":
		// Env vars, the autoCompactEnabled, outputStyle and
		// disableAllHooks settings, --max-turns, --max-budget-usd,
		// --add-dir, --append-system-prompt, --allowedTools and
		// --disallowedTools; the adapter takes the same as SDK options.
		return Caps{Compact: "percent", CompactToggle: true, MaxTurns: true, Budget: true, Dirs: true, Instructions: true,
			OutputStyle: true, Tools: true, HooksOff: true}
	case "codex":
		// model_auto_compact_token_limit, web_search, approvals_reviewer,
		// sandbox_workspace_write.network_access and .writable_roots are
		// config keys; the developer instructions go with thread/start
		// (the built-in driver) or as session/new's systemPrompt (the
		// adapter).
		return Caps{Compact: "tokens", Dirs: true, Instructions: true, WebSearch: true, NetworkAccess: true, ApprovalsReviewer: true}
	case "goose":
		return Caps{Compact: "fraction", CompactToggle: true, MaxTurns: true, Unverified: true}
	case "antigravity", "agy":
		return Caps{Compact: "tokens_or_percent", Unverified: true}
	case "copilot":
		return Caps{Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Tools: true, Sandbox: true, MaxAICredits: true, Unverified: true}
	}
	return Caps{}
}

// Apply turns settings into what a session of program starts with.
// model, mode and effort are the session's ("" when unset): a built-in
// driver takes the model and effort at launch, Copilot its effort, and
// Goose and Antigravity the mode they name themselves (mode is the
// program's own id, which the session keeps only when it is no
// permission mode of Paddock's).
func Apply(program, driver, model, mode, effort string, s Settings) Launch {
	l := Launch{Env: map[string]string{}, Options: map[string]any{}}
	for k, v := range s.Options {
		l.Options[k] = v
	}
	native := driver == "native"
	skip := func(what string) { l.Skipped = append(l.Skipped, what) }
	c := s.Compact
	if c == nil {
		c = &Compact{}
	}
	dirs := cleanDirs(s.Dirs)
	switch program {
	case "claude":
		// https://code.claude.com/docs/en/env-vars: the percentage (1-100)
		// of the window at which auto-compaction triggers, or the window
		// as a token count of 100000 or more.
		if c.At > 0 {
			l.Env["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"] = strconv.Itoa(clamp(int(math.Round(c.At*100)), 1, 100))
		}
		if c.Tokens >= 100000 {
			l.Env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = strconv.FormatInt(c.Tokens, 10)
		} else if c.Tokens > 0 {
			skip("compact at fewer than 100000 tokens")
		}
		// settings-reference: any settings file.
		settings := map[string]any{}
		if c.Auto != nil {
			settings["autoCompactEnabled"] = *c.Auto
		}
		if st := strings.TrimSpace(s.OutputStyle); st != "" {
			settings["outputStyle"] = st
		}
		if s.HooksOff {
			settings["disableAllHooks"] = true
		}
		allow, deny := cleanList(s.AllowedTools), cleanList(s.DisallowedTools)
		if native {
			var args []string
			// Variadic flags: their values end at the next flag.
			if len(allow) > 0 {
				args = append(args, append([]string{"--allowedTools"}, allow...)...)
			}
			if len(deny) > 0 {
				args = append(args, append([]string{"--disallowedTools"}, deny...)...)
			}
			if len(settings) > 0 {
				b, _ := json.Marshal(settings)
				args = append(args, "--settings", string(b))
			}
			if s.MaxTurns > 0 {
				args = append(args, "--max-turns", strconv.Itoa(s.MaxTurns))
			}
			if s.BudgetUSD > 0 {
				args = append(args, "--max-budget-usd", formatFloat(s.BudgetUSD))
			}
			for _, d := range dirs {
				args = append(args, "--add-dir", d)
			}
			if s.Instructions != "" {
				args = append(args, "--append-system-prompt", s.Instructions)
			}
			args = append(args, s.Args...)
			l.Meta = paddockMeta(model, effort, args, nil, "")
			l.OwnModel = true
			break
		}
		// The adapter passes _meta.claudeCode.options to the Agent SDK.
		opts := map[string]any{}
		if len(settings) > 0 {
			opts["settings"] = settings
		}
		if len(allow) > 0 {
			opts["allowedTools"] = allow
		}
		if len(deny) > 0 {
			opts["disallowedTools"] = deny
		}
		if s.MaxTurns > 0 {
			opts["maxTurns"] = s.MaxTurns
		}
		if s.BudgetUSD > 0 {
			opts["maxBudgetUsd"] = s.BudgetUSD
		}
		// A pool model goes as the SDK's model option (claude --model):
		// the adapter's own rows list Claude's models alone and would
		// match claude/claude-opus-5-5 to its opus row, which is not the
		// pool's. Its environment's ANTHROPIC_MODEL it would match too.
		if PoolModel(model) {
			opts["model"] = model
			l.LaunchModel = true
		}
		if len(opts) > 0 {
			l.Meta = map[string]any{"claudeCode": map[string]any{"options": opts}}
		}
		l.Dirs, l.Prompt = dirs, s.Instructions
		if s.Instructions != "" {
			l.PromptMeta = map[string]any{"systemPrompt": map[string]any{"append": s.Instructions}}
		}
		l.Args = append(l.Args, s.Args...)
	case "codex":
		// https://developers.openai.com/codex/config-reference
		cfg := map[string]any{}
		if c.Tokens > 0 {
			cfg["model_auto_compact_token_limit"] = c.Tokens
		}
		if c.At > 0 && c.Tokens == 0 {
			skip("compact at a share of the window (Codex takes a token count)")
		}
		if c.Auto != nil {
			skip("auto-compact on/off")
		}
		if v, ok := l.Options["web_search"].(string); ok {
			delete(l.Options, "web_search") // a config key, not a session option
			if v != "" {
				cfg["web_search"] = v
			}
		}
		if v := strings.TrimSpace(s.ApprovalsReviewer); v != "" {
			cfg["approvals_reviewer"] = v
		}
		if s.MaxTurns > 0 {
			skip("max turns")
		}
		if s.BudgetUSD > 0 {
			skip("budget")
		}
		if native {
			var args []string
			if len(dirs) > 0 {
				b, _ := json.Marshal(dirs) // a JSON array of strings is a TOML one
				args = append(args, "-c", "sandbox_workspace_write.writable_roots="+string(b))
			}
			if s.NetworkAccess != nil {
				args = append(args, "-c", "sandbox_workspace_write.network_access="+strconv.FormatBool(*s.NetworkAccess))
			}
			args = append(args, s.Args...)
			l.Meta = paddockMeta(model, effort, args, cfg, s.Instructions)
			l.OwnModel = true
			break
		}
		sw := map[string]any{}
		if len(dirs) > 0 {
			sw["writable_roots"] = dirs
		}
		if s.NetworkAccess != nil {
			sw["network_access"] = *s.NetworkAccess
		}
		if len(sw) > 0 {
			cfg["sandbox_workspace_write"] = sw
		}
		// The model goes as the config's model: what thread/start and
		// thread/resume are given, so a resumed thread goes on with the
		// model it recorded rather than Codex's default (which Codex warns
		// of). A Codex model of the pool (codex/gpt-6-luna) goes as itself,
		// as the row the session then runs (the gateway serves it from the
		// pool); any other pool model as the ref, with its effort, since
		// the adapter's model option takes only the models Codex lists.
		if model != "" && model != "default" {
			if id, ok := strings.CutPrefix(model, "codex/"); ok && id != "" {
				cfg["model"] = id
			} else {
				cfg["model"] = model
			}
		}
		if PoolModel(model) && cfg["model"] == model {
			if effort != "" {
				cfg["model_reasoning_effort"] = effort
				l.OwnEffort = true
			}
			l.LaunchModel = true
		}
		if len(cfg) > 0 {
			l.JSONEnv = map[string]map[string]any{"CODEX_CONFIG": cfg}
		}
		l.Prompt = s.Instructions
		l.Args = append(l.Args, s.Args...)
	case "goose":
		// GOOSE_AUTO_COMPACT_THRESHOLD: a float between 0.0 and 1.0,
		// disabled at 0.0; GOOSE_MAX_TURNS: an integer.
		switch {
		case c.Auto != nil && !*c.Auto:
			l.Env["GOOSE_AUTO_COMPACT_THRESHOLD"] = "0.0"
		case c.At > 0:
			l.Env["GOOSE_AUTO_COMPACT_THRESHOLD"] = formatFloat(math.Min(c.At, 1))
		case c.Tokens > 0:
			skip("compact at a token count (Goose takes a share of the window)")
		}
		if s.MaxTurns > 0 {
			l.Env["GOOSE_MAX_TURNS"] = strconv.Itoa(s.MaxTurns)
		}
		// GOOSE_MODE: auto, approve or smart_approve. GOOSE_MODEL: the
		// model, of the provider Paddock's wiring (or the user's own
		// GOOSE_PROVIDER, an Extra environment line) names.
		switch mode {
		case "auto", "approve", "smart_approve":
			l.Env["GOOSE_MODE"] = mode
		}
		if own(model) {
			l.Env["GOOSE_MODEL"] = model
		}
		if s.BudgetUSD > 0 {
			skip("budget")
		}
		l.Dirs, l.Prompt = dirs, s.Instructions
		l.Args = append(l.Args, s.Args...)
	case "antigravity", "agy":
		// AGY_CLI_AUTO_COMPACT_OVERRIDE: a token count (700000, 800K,
		// 0.5M) or a percentage of the window (80%); --mode (accept-edits,
		// auto, plan) and --effort for the session.
		switch {
		case c.Tokens > 0:
			l.Env["AGY_CLI_AUTO_COMPACT_OVERRIDE"] = strconv.FormatInt(c.Tokens, 10)
		case c.At > 0:
			l.Env["AGY_CLI_AUTO_COMPACT_OVERRIDE"] = strconv.Itoa(clamp(int(math.Round(c.At*100)), 1, 100)) + "%"
		}
		if c.Auto != nil {
			skip("auto-compact on/off")
		}
		switch mode {
		case "accept-edits", "auto", "plan":
			l.Args = append(l.Args, "--mode="+mode)
		}
		if effort != "" {
			l.Args = append(l.Args, "--effort="+effort)
			l.OwnEffort = true
		}
		general(&l, s, dirs, skip)
	case "copilot":
		// copilot --effort=LEVEL (low, medium, high, xhigh, max).
		if effort != "" {
			l.Args = append(l.Args, "--effort="+effort)
			l.OwnEffort = true
		}
		// COPILOT_MODEL, --sandbox, --max-ai-credits, and --allow-tool /
		// --deny-tool (a comma-separated list each).
		// A pool model (provider/model) is Copilot's BYOK model
		// paddock/provider/model (wireCopilot): by the pool's name alone
		// it is "not available" (verified with Copilot CLI 1.0.123).
		if strings.Contains(model, "/") {
			l.Env["COPILOT_MODEL"] = ours + "/" + model
		} else if own(model) {
			l.Env["COPILOT_MODEL"] = model
		}
		if s.Sandbox {
			l.Args = append(l.Args, "--sandbox")
		}
		if s.MaxAICredits > 0 {
			l.Args = append(l.Args, "--max-ai-credits="+formatFloat(s.MaxAICredits))
		}
		if allow := cleanList(s.AllowedTools); len(allow) > 0 {
			l.Args = append(l.Args, "--allow-tool="+strings.Join(allow, ","))
		}
		if deny := cleanList(s.DisallowedTools); len(deny) > 0 {
			l.Args = append(l.Args, "--deny-tool="+strings.Join(deny, ","))
		}
		general(&l, s, dirs, skip) // auto-compact: Paddock's, between turns
	case "opencode":
		// OpenCode allows every edit and command unless its config says
		// "ask" (2.4.6: a default allow-all rule; config rules come after
		// it). Asked, its ACP server sends session/request_permission,
		// and Paddock answers by the session's mode (edits inside the
		// workspace in edit mode, everything in bypass). Given for this
		// process only, in OPENCODE_CONFIG_CONTENT, which OpenCode merges
		// over its config files: the person's own OpenCode is unchanged.
		l.JSONEnv = map[string]map[string]any{"OPENCODE_CONFIG_CONTENT": {"permission": map[string]any{"edit": "ask", "bash": "ask"}}}
		general(&l, s, dirs, skip)
	default:
		general(&l, s, dirs, skip) // so is this program's
	}
	// What a program has no field for is said, not dropped silently.
	caps := Supports(program, driver)
	for _, x := range []struct {
		set  bool
		has  bool
		name string
	}{
		{s.OutputStyle != "", caps.OutputStyle, "output style"},
		{len(s.AllowedTools) > 0 || len(s.DisallowedTools) > 0, caps.Tools, "allowed and disallowed tools"},
		{s.HooksOff, caps.HooksOff, "hooks off"},
		{s.NetworkAccess != nil, caps.NetworkAccess, "network access in the sandbox"},
		{s.ApprovalsReviewer != "", caps.ApprovalsReviewer, "approvals reviewer"},
		{s.Sandbox, caps.Sandbox, "sandbox"},
		{s.MaxAICredits > 0, caps.MaxAICredits, "AI credit limit"},
	} {
		if x.set && !x.has {
			skip(x.name)
		}
	}
	for k, v := range s.Env {
		l.Env[k] = v
	}
	sort.Strings(l.Skipped)
	return l
}

// general is what any ACP agent takes: directories and a system prompt
// when it advertises them, and the extra arguments.
func general(l *Launch, s Settings, dirs []string, skip func(string)) {
	if s.MaxTurns > 0 {
		skip("max turns")
	}
	if s.BudgetUSD > 0 {
		skip("budget")
	}
	l.Dirs, l.Prompt = dirs, s.Instructions
	l.Args = append(l.Args, s.Args...)
}

// paddockMeta is _meta.paddock, what Paddock's built-in drivers read
// (native/claude.Launch, native/codex.Launch).
func paddockMeta(model, effort string, args []string, config map[string]any, instructions string) map[string]any {
	p := map[string]any{}
	if model != "" {
		p["model"] = model
	}
	if effort != "" {
		p["effort"] = effort
	}
	if len(args) > 0 {
		p["args"] = args
	}
	if len(config) > 0 {
		p["config"] = config
	}
	if instructions != "" {
		p["instructions"] = instructions
	}
	if len(p) == 0 {
		return nil
	}
	return map[string]any{"paddock": p}
}

// cleanDirs keeps the absolute paths, cleaned, once each.
func cleanDirs(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range dirs {
		d = strings.TrimSpace(d)
		if d == "" || !filepath.IsAbs(d) {
			continue
		}
		d = filepath.Clean(d)
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// cleanList trims the entries and keeps each non-empty one once.
func cleanList(list []string) []string {
	var out []string
	for _, x := range list {
		if x = strings.TrimSpace(x); x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// PoolModel reports whether model is one of the quota pool's
// (provider/model, group/NAME) for Claude Code or Codex, whose own models
// have no slash in their names.
func PoolModel(model string) bool { return strings.Contains(model, "/") }

// ModelRowFor is the agent's own model row, among values, that runs ref,
// one of Paddock's pool models (provider/model): the row whose value is
// that model's id (Codex lists gpt-6-luna, which the gateway serves from
// the pool), or the one Paddock's wiring named after the ref (its
// provider is "paddock": paddock/claude/claude-opus-5-5, Droid's
// custom:paddock/...). One row only: an alias (Claude Code's opus) is not
// taken for an id, since nothing the agent reports says which model it
// resolves to, and a ref that two rows answer picks neither.
func ModelRowFor(values []string, ref string) (string, bool) {
	provider, id, ok := strings.Cut(ref, "/")
	if !ok || provider == "" || id == "" {
		return "", false
	}
	found := ""
	for _, v := range values {
		match := v == ours+"/"+ref || v == "custom:"+ours+"/"+ref || (provider != "group" && v == id)
		if !match || v == found {
			continue
		}
		if found != "" {
			return "", false
		}
		found = v
	}
	return found, found != ""
}

// TakesPoolModels reports whether program can be started on any of the
// quota pool's models, through either driver: Claude Code and Codex take
// one at launch (the built-in drivers with session/new, the adapters as
// above). Any other agent reaches the pool through its own config, wired
// to one model of it (Use), and names its models itself.
func TakesPoolModels(program string) bool { return program == "claude" || program == "codex" }

// own reports whether model is one the program can be asked for by name
// (not one of Paddock's model groups).
func own(model string) bool { return model != "" && !strings.HasPrefix(model, "group/") }

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// MergeJSON merges the JSON object extra into the JSON object base (a
// string, "" for none), objects into objects, and returns the result.
func MergeJSON(base string, extra map[string]any) (string, error) {
	dst := map[string]any{}
	if strings.TrimSpace(base) != "" {
		if err := json.Unmarshal([]byte(base), &dst); err != nil {
			return "", fmt.Errorf("not a JSON object: %w", err)
		}
	}
	mergeMaps(dst, extra)
	b, err := json.Marshal(dst)
	return string(b), err
}

func mergeMaps(dst, src map[string]any) {
	for k, v := range src {
		if sm, ok := v.(map[string]any); ok {
			if dm, ok := dst[k].(map[string]any); ok {
				mergeMaps(dm, sm)
				continue
			}
		}
		dst[k] = v
	}
}
