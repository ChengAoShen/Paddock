package agentcfg

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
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
		len(s.Options) == 0 && len(s.Env) == 0 && len(s.Args) == 0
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
// Only what was seen to work against the program itself is offered:
// Claude Code and Codex, both ways. Goose, Antigravity and Copilot keep
// their Apply mapping (a default set through the API still reaches
// them), but the editor does not offer it until it has been seen to work.
func Supports(program, driver string) Caps {
	switch program {
	case "claude":
		// Env vars, the autoCompactEnabled setting, --max-turns,
		// --max-budget-usd, --add-dir, --append-system-prompt; the
		// adapter takes the same as SDK options.
		return Caps{Compact: "percent", CompactToggle: true, MaxTurns: true, Budget: true, Dirs: true, Instructions: true}
	case "codex":
		// model_auto_compact_token_limit, web_search and
		// sandbox_workspace_write.writable_roots are config keys; the
		// developer instructions go with thread/start (the built-in
		// driver) or as session/new's systemPrompt (the adapter).
		return Caps{Compact: "tokens", Dirs: true, Instructions: true, WebSearch: true}
	}
	return Caps{}
}

// Apply turns settings into what a session of program starts with.
// model and effort are the session's ("" when unset): a built-in driver
// takes them at launch, and so does Copilot's effort.
func Apply(program, driver, model, effort string, s Settings) Launch {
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
		var settings map[string]any
		if c.Auto != nil {
			settings = map[string]any{"autoCompactEnabled": *c.Auto} // settings-reference: any settings file
		}
		if native {
			var args []string
			if settings != nil {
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
		if settings != nil {
			opts["settings"] = settings
		}
		if s.MaxTurns > 0 {
			opts["maxTurns"] = s.MaxTurns
		}
		if s.BudgetUSD > 0 {
			opts["maxBudgetUsd"] = s.BudgetUSD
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
			args = append(args, s.Args...)
			l.Meta = paddockMeta(model, effort, args, cfg, s.Instructions)
			l.OwnModel = true
			break
		}
		if len(dirs) > 0 {
			cfg["sandbox_workspace_write"] = map[string]any{"writable_roots": dirs}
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
		if s.BudgetUSD > 0 {
			skip("budget")
		}
		l.Dirs, l.Prompt = dirs, s.Instructions
		l.Args = append(l.Args, s.Args...)
	case "antigravity", "agy":
		// AGY_CLI_AUTO_COMPACT_OVERRIDE: a token count (700000) or a
		// percentage of the window (80%).
		switch {
		case c.Tokens > 0:
			l.Env["AGY_CLI_AUTO_COMPACT_OVERRIDE"] = strconv.FormatInt(c.Tokens, 10)
		case c.At > 0:
			l.Env["AGY_CLI_AUTO_COMPACT_OVERRIDE"] = strconv.Itoa(clamp(int(math.Round(c.At*100)), 1, 100)) + "%"
		}
		if c.Auto != nil {
			skip("auto-compact on/off")
		}
		general(&l, s, dirs, skip)
	case "copilot":
		// copilot --effort=LEVEL (low, medium, high, xhigh, max).
		if effort != "" {
			l.Args = append(l.Args, "--effort="+effort)
			l.OwnEffort = true
		}
		general(&l, s, dirs, skip) // auto-compact: Paddock's, between turns
	default:
		general(&l, s, dirs, skip) // so is this program's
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
