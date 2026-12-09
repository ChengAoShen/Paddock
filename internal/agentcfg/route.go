package agentcfg

import (
	"encoding/json"
	"sort"
	"strings"
)

// How a session of Claude Code or Codex is held to the way it reaches its
// models, whatever the program's own config and the environment say.
//
// Paddock gives the gateway to Claude Code and Codex at launch, never by
// writing their config files, so a session that ends (stopped, crashed)
// leaves nothing to put back. What can still take a session the wrong
// way is the program's own config: Claude Code puts its settings.json
// "env" over the environment it is started with, so a base URL there
// (another proxy, or Paddock's gateway wired by `paddock use`) wins over
// the one a pool session is given, and a cloud switch
// (CLAUDE_CODE_USE_BEDROCK…) sends it past any base URL; a Codex whose
// config.toml names another model_provider never reads openai_base_url.
// A --settings given at launch goes over settings.json key by key (Magpie
// found so with Claude Code 2.1.318), and a -c over config.toml, so the
// overrides below go there.

// ClaudeCloudSwitches send Claude Code's requests to a cloud's endpoint in
// place of ANTHROPIC_BASE_URL (the list Magpie keeps, agentenv).
var ClaudeCloudSwitches = []string{
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
	"CLAUDE_CODE_USE_ANTHROPIC_AWS", "CLAUDE_CODE_USE_ANTHROPIC_GOOGLE_CLOUD", "CLAUDE_CODE_USE_MANTLE",
}

// AnthropicBase is Claude Code's own endpoint, what a direct session is
// put back on when its settings point at Paddock's gateway.
const AnthropicBase = "https://api.anthropic.com"

// Overrides are what a launch puts over the program's own config: Claude
// Code's settings env and other settings keys, Codex's config keys.
type Overrides struct {
	ClaudeEnv      map[string]string
	ClaudeSettings map[string]any
	Codex          map[string]any
}

// IsZero reports whether o overrides nothing.
func (o Overrides) IsZero() bool {
	return len(o.ClaudeEnv) == 0 && len(o.ClaudeSettings) == 0 && len(o.Codex) == 0
}

// Claude is o's Claude Code settings (a --settings object), its env in them.
func (o Overrides) Claude() map[string]any {
	st := map[string]any{}
	for k, v := range o.ClaudeSettings {
		st[k] = v
	}
	if len(o.ClaudeEnv) > 0 {
		env := map[string]any{}
		for k, v := range o.ClaudeEnv {
			env[k] = v
		}
		st["env"] = env
	}
	return st
}

// PoolOverrides hold a pool session of program on gateway (the URL the
// session is given; env the gateway variables it is given): Claude Code's
// base URL and header again over its settings.json, its cloud switches
// off; Codex on its built-in OpenAI provider, the one openai_base_url
// moves.
func PoolOverrides(program string, env map[string]string) Overrides {
	switch program {
	case "claude":
		o := map[string]string{}
		for _, k := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_CUSTOM_HEADERS"} {
			if v := env[k]; v != "" {
				o[k] = v
			}
		}
		for _, k := range ClaudeCloudSwitches {
			o[k] = ""
		}
		return Overrides{ClaudeEnv: o}
	case "codex":
		return Overrides{Codex: map[string]any{"model_provider": "openai"}}
	}
	return Overrides{}
}

// DirectOverrides keep a direct session of program off Paddock's gateway
// at base when the program's own config points there (wired by `paddock
// use`, a profile, or `paddock defaults`): Claude Code back on its own
// endpoint and sign-in, without the gateway's key or model refs; Codex on
// its built-in OpenAI provider. None when the config is its own.
func DirectOverrides(e Env, program, base string) Overrides {
	a := Find(program)
	if a == nil || base == "" {
		return Overrides{}
	}
	d := read(a.Files(e).Config)
	switch program {
	case "claude":
		if !atBase(str(d, "env", "ANTHROPIC_BASE_URL"), base) {
			return Overrides{}
		}
		o := map[string]string{"ANTHROPIC_BASE_URL": AnthropicBase}
		if str(d, "env", "ANTHROPIC_AUTH_TOKEN") != "" {
			o["ANTHROPIC_AUTH_TOKEN"] = ""
		}
		for _, k := range claudeModelEnv {
			if strings.Contains(str(d, "env", k), "/") {
				o[k] = ""
			}
		}
		return Overrides{ClaudeEnv: o}
	case "codex":
		if !stateCodex(e, base).Gateway {
			return Overrides{}
		}
		return Overrides{Codex: map[string]any{"model_provider": "openai"}}
	}
	return Overrides{}
}

// Over puts o over the launch of a session of program through driver:
// Claude Code's env as (part of) its --settings, through the built-in
// driver's arguments or the adapter's SDK options; Codex's keys as -c
// overrides of the built-in driver's app-server or the adapter's
// CODEX_CONFIG.
func (l *Launch) Over(program, driver string, o Overrides) {
	if o.IsZero() {
		return
	}
	native := driver == "native"
	switch {
	case program == "claude" && (len(o.ClaudeEnv) > 0 || len(o.ClaudeSettings) > 0):
		if native {
			p := l.paddock()
			args, _ := p["args"].([]string)
			p["args"] = WithSettings(args, o.Claude())
			return
		}
		if l.Meta == nil {
			l.Meta = map[string]any{}
		}
		cc, _ := l.Meta["claudeCode"].(map[string]any)
		if cc == nil {
			cc = map[string]any{}
			l.Meta["claudeCode"] = cc
		}
		opts, _ := cc["options"].(map[string]any)
		if opts == nil {
			opts = map[string]any{}
			cc["options"] = opts
		}
		st, _ := opts["settings"].(map[string]any)
		if st == nil {
			st = map[string]any{}
			opts["settings"] = st
		}
		mergeMaps(st, o.Claude())
	case program == "codex" && len(o.Codex) > 0:
		if native {
			p := l.paddock()
			args, _ := p["args"].([]string)
			for _, k := range sortedKeys(o.Codex) {
				b, _ := json.Marshal(o.Codex[k])
				args = append(args, "-c", k+"="+string(b))
			}
			p["args"] = args
			return
		}
		if l.JSONEnv == nil {
			l.JSONEnv = map[string]map[string]any{}
		}
		if l.JSONEnv["CODEX_CONFIG"] == nil {
			l.JSONEnv["CODEX_CONFIG"] = map[string]any{}
		}
		// What the launch itself set (the session's model) stays.
		for k, v := range o.Codex {
			if _, set := l.JSONEnv["CODEX_CONFIG"][k]; !set {
				l.JSONEnv["CODEX_CONFIG"][k] = v
			}
		}
	}
}

// paddock is the built-in drivers' _meta.paddock, made when missing.
func (l *Launch) paddock() map[string]any {
	if l.Meta == nil {
		l.Meta = map[string]any{}
	}
	p, _ := l.Meta["paddock"].(map[string]any)
	if p == nil {
		p = map[string]any{}
		l.Meta["paddock"] = p
	}
	return p
}

// WithSettings puts settings into the --settings JSON of Claude Code's
// args (it takes one --settings: a second would replace the first),
// adding one when there is none.
func WithSettings(args []string, settings map[string]any) []string {
	out := append([]string(nil), args...)
	for i := 0; i+1 < len(out); i++ {
		if out[i] != "--settings" || !strings.HasPrefix(strings.TrimSpace(out[i+1]), "{") {
			continue
		}
		if merged, err := MergeJSON(out[i+1], settings); err == nil {
			out[i+1] = merged
			return out
		}
	}
	b, _ := json.Marshal(settings)
	return append(out, "--settings", string(b))
}

// OwnModel is model as program's own sign-in names it, for a session that
// does not go through the pool: a bare model as it is, a pool ref of the
// program's own vendor (claude/claude-opus-5-5 for Claude Code,
// codex/gpt-6-luna for Codex) without its provider, and "" (the program's
// own default) for any other pool model or group, which its sign-in
// cannot serve. Programs other than Claude Code and Codex name their own
// models with a slash: theirs stay as they are.
func OwnModel(program, model string) string {
	if !TakesPoolModels(program) || !strings.Contains(model, "/") {
		return model
	}
	if id, ok := strings.CutPrefix(model, program+"/"); ok && id != "" && !strings.Contains(id, "/") {
		return id
	}
	return ""
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
