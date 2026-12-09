package agentcfg

import (
	"encoding/json"
	"fmt"

	"path/filepath"
	"strconv"
	"strings"

	"paddock/internal/agentcfg/edit"
	"paddock/internal/modelinfo"
)

// Each agent's wiring, per its docs: the gateway as a provider of its own
// named "paddock", the model picked on it. Entries other than Paddock's
// stay where they are.

const ours = "paddock"

func init() {
	for id, f := range map[string]struct {
		wire  func(*Wiring) error
		state func(Env, string) State
	}{
		"claude":    {wireClaude, stateClaude},
		"codex":     {wireCodex, stateCodex},
		"gemini":    {wireGemini, stateGemini},
		"opencode":  {wireOpenCode, stateOpenCode},
		"qwen":      {wireQwen, stateQwen},
		"kimi":      {wireKimi, stateKimi},
		"copilot":   {wireCopilot, stateCopilot},
		"crush":     {wireCrush, stateCrush},
		"droid":     {wireDroid, stateDroid},
		"goose":     {wireGoose, stateGoose},
		"agy":       {wireAgy, stateAgy},
		"codewhale": {wireCodewhale, stateCodewhale},
		"pi":        {wirePi, statePi},
		"hermes":    {wireHermes, stateHermes},
		"openclaw":  {wireOpenClaw, stateOpenClaw},
		"qoder":     {wireQoder, stateQoder},
	} {
		a := Find(id)
		a.wire, a.state = f.wire, f.state
	}
}

func (w *Wiring) v1() string { return strings.TrimRight(w.Base, "/") + "/v1" }

// window is the model's context window as a program is told it: the one
// Paddock knows, else modelinfo.Unknown.
func (w *Wiring) window() int { return w.Info.WindowOr() }

// reasons says the model takes reasoning efforts, as far as Paddock knows.
func (w *Wiring) reasons() bool { return len(w.Info.Efforts) > 0 }

// inputs are the kinds of input the model takes, in the words of the
// programs that take a list (Pi, OpenClaw, OpenCode).
func (w *Wiring) inputs() []string {
	if w.Info.Images {
		return []string{"text", "image"}
	}
	return []string{"text"}
}

// value decodes a JSON value at path (nil when missing).
func value(d edit.Doc, path ...string) any {
	r, ok := d.Get(path...)
	if !ok {
		return nil
	}
	var v any
	_ = json.Unmarshal(edit.StripJSONC([]byte(r)), &v)
	return v
}

// without is list l minus the objects whose key k satisfies drop.
func without(l any, k string, drop func(string) bool) []any {
	out := []any{}
	items, _ := l.([]any)
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if s, _ := m[k].(string); drop(s) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

func is(v string) func(string) bool { return func(s string) bool { return s == v } }

func str(d edit.Doc, path ...string) string {
	if d == nil {
		return ""
	}
	s, _ := d.Str(path...)
	return s
}

func atBase(u, base string) bool {
	return base != "" && strings.HasPrefix(u, strings.TrimRight(base, "/"))
}

// ---- Claude Code: settings.json "env" ----

var claudeModelEnv = []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"}

// Claude Code goes through Paddock's gateway like every other agent (as in
// magpie): a Claude model keeps its own sign-in, passed through, and a
// gateway ref (provider/model) is served from the pool. Remote control is
// Paddock's own; `--direct` (Gateway false) puts it back on
// api.anthropic.com for anyone who wants Claude's built-in Remote Control.
func wireClaude(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	ref := strings.Contains(w.Model, "/")
	dropModels := func() error {
		for _, k := range claudeModelEnv {
			if err := d.Delete("env", k); err != nil {
				return err
			}
		}
		return nil
	}
	if !w.Gateway {
		if ref {
			return fmt.Errorf("%q is a gateway model: drop --direct to route Claude Code through Paddock", w.Model)
		}
		if atBase(str(d, "env", "ANTHROPIC_BASE_URL"), w.Base) {
			for _, k := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"} {
				if err := d.Delete("env", k); err != nil {
					return err
				}
			}
			if err := dropModels(); err != nil {
				return err
			}
		}
		return d.Set(w.Model, "model")
	}
	if err := d.Set(w.Base, "env", "ANTHROPIC_BASE_URL"); err != nil {
		return err
	}
	if !ref {
		if str(d, "env", "ANTHROPIC_AUTH_TOKEN") == w.Key {
			if err := d.Delete("env", "ANTHROPIC_AUTH_TOKEN"); err != nil {
				return err
			}
		}
		if err := dropModels(); err != nil {
			return err
		}
		return d.Set(w.Model, "model")
	}
	if err := d.Set(w.Key, "env", "ANTHROPIC_AUTH_TOKEN"); err != nil {
		return err
	}
	for _, k := range claudeModelEnv {
		if err := d.Set(w.Model, "env", k); err != nil {
			return err
		}
	}
	// the window Claude Code takes a model it does not know for (facts.go);
	// a Claude model it knows by its name
	if !modelinfo.ClaudeNamed(w.Model) {
		return d.Set(strconv.Itoa(w.window()), "env", claudeContextEnv)
	}
	return nil
}

func stateClaude(e Env, base string) State {
	d := read(Find("claude").Files(e).Config)
	if d == nil {
		return State{}
	}
	s := State{Model: str(d, "model"), Gateway: atBase(str(d, "env", "ANTHROPIC_BASE_URL"), base)}
	if m := str(d, "env", "ANTHROPIC_MODEL"); m != "" {
		s.Model = m
	}
	return s
}

// ---- Codex: config.toml model_provider ----

func wireCodex(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	for _, kv := range [][2]string{{"model", w.Model}, {"model_provider", ours}} {
		if err := d.Set(kv[1], kv[0]); err != nil {
			return err
		}
	}
	// the window Codex compacts against, for a model its own catalog does
	// not have (a pool session gets a whole catalog instead: codexcat)
	if err := d.Set(w.window(), "model_context_window"); err != nil {
		return err
	}
	for _, kv := range [][2]string{{"name", "Paddock"}, {"base_url", w.v1()}, {"wire_api", "responses"},
		{"experimental_bearer_token", w.Key}} {
		if err := d.Set(kv[1], "model_providers", ours, kv[0]); err != nil {
			return err
		}
	}
	return nil
}

func stateCodex(e Env, base string) State {
	d := read(Find("codex").Files(e).Config)
	if d == nil {
		return State{}
	}
	p := str(d, "model_provider")
	return State{Model: str(d, "model"), Gateway: p != "" && atBase(str(d, "model_providers", p, "base_url"), base)}
}

// ---- Gemini CLI: settings.json + ~/.gemini/.env ----

func wireGemini(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	env, err := w.Doc(filepath.Join(filepath.Dir(w.files.Config), ".env"))
	if err != nil {
		return err
	}
	if err := env.Set(w.Base, "GOOGLE_GEMINI_BASE_URL"); err != nil {
		return err
	}
	if err := env.Set(w.Key, "GEMINI_API_KEY"); err != nil {
		return err
	}
	if err := d.Set("gemini-api-key", "security", "auth", "selectedType"); err != nil {
		return err
	}
	return d.Set(w.Model, "model", "name")
}

func stateGemini(e Env, base string) State {
	cfg := Find("gemini").Files(e).Config
	s := State{Model: str(read(cfg), "model", "name")}
	s.Gateway = atBase(str(read(filepath.Join(filepath.Dir(cfg), ".env")), "GOOGLE_GEMINI_BASE_URL"), base)
	return s
}

// ---- OpenCode: a provider of its own; OpenCode 2 renamed the keys ----

func wireOpenCode(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	// limit: the window and the reply limit (0, OpenCode's own default,
	// when not known), which OpenCode compacts by; modalities its input
	m := map[string]any{"name": w.Model, "limit": map[string]any{"context": w.window(), "output": w.Info.MaxOutput}}
	if w.Info.Images {
		m["modalities"] = map[string]any{"input": w.inputs(), "output": []string{"text"}}
	}
	if w.reasons() {
		m["reasoning"] = true
	}
	models := map[string]any{w.Model: m}
	if OpenCodeV2(w.Version, d) {
		err = d.Set(map[string]any{"name": "Paddock", "package": "@opencode/ai/providers/openai-compatible",
			"settings": map[string]any{"baseURL": w.v1(), "apiKey": w.Key}, "models": models}, "providers", ours)
	} else {
		err = d.Set(map[string]any{"name": "Paddock", "npm": "@ai-sdk/openai-compatible",
			"options": map[string]any{"baseURL": w.v1(), "apiKey": w.Key}, "models": models}, "provider", ours)
	}
	if err != nil {
		return err
	}
	return d.Set(ours+"/"+w.Model, "model")
}

// OpenCodeV2 says whether the installed OpenCode is 2.x; with no binary to
// ask, a config already in 1.x's words ("provider") is 1.x.
func OpenCodeV2(version string, d edit.Doc) bool {
	if m := major(version); m >= 0 {
		return m >= 2
	}
	return !d.Has("provider")
}

func stateOpenCode(e Env, base string) State {
	m := str(read(Find("opencode").Files(e).Config), "model")
	rest, ok := strings.CutPrefix(m, ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok}
}

// ---- Qwen Code: 1.x providers object, 0.x modelProviders arrays ----

const qwenKeyEnv = "PADDOCK_API_KEY"

func wireQwen(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	if err := d.Set("openai", "security", "auth", "selectedType"); err != nil {
		return err
	}
	if m := major(w.Version); m >= 1 || m < 0 && d.Has("providers") {
		if err := d.Set(map[string]any{"baseUrl": w.v1(), "apiKey": w.Key, "model": w.Model,
			"models": []any{map[string]any{"model": w.Model, "displayName": w.Model, "contextWindow": w.window(),
				"capabilities": map[string]any{"vision": w.Info.Images}}}}, "providers", ours); err != nil {
			return err
		}
		return d.Set(ours+"/"+w.Model, "model", "name")
	}
	l := without(value(d, "modelProviders", "openai"), "envKey", is(qwenKeyEnv))
	l = append(l, map[string]any{"id": w.Model, "name": w.Model, "baseUrl": w.v1(), "envKey": qwenKeyEnv,
		"generationConfig": map[string]any{"contextWindowSize": w.window()}})
	if err := d.Set(l, "modelProviders", "openai"); err != nil {
		return err
	}
	if err := d.Set(w.Key, "env", qwenKeyEnv); err != nil {
		return err
	}
	return d.Set(w.Model, "model", "name")
}

func stateQwen(e Env, base string) State {
	d := read(Find("qwen").Files(e).Config)
	if d == nil {
		return State{}
	}
	m := str(d, "model", "name")
	if rest, ok := strings.CutPrefix(m, ours+"/"); ok {
		return State{Model: rest, Gateway: true}
	}
	items, _ := value(d, "modelProviders", "openai").([]any)
	for _, it := range items {
		if e, ok := it.(map[string]any); ok && e["id"] == m {
			u, _ := e["baseUrl"].(string)
			return State{Model: m, Gateway: atBase(u, base)}
		}
	}
	return State{Model: m}
}

// ---- Kimi Code: config.toml provider + model table ----

func wireKimi(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	// Kimi refuses a default_model or model naming something missing:
	// provider first, then the model, then the default
	for _, kv := range []struct {
		path []string
		v    any
	}{
		{[]string{"providers", ours, "type"}, "kimi"},
		{[]string{"providers", ours, "base_url"}, w.v1()},
		{[]string{"providers", ours, "api_key"}, w.Key},
		{[]string{"models", ours + "/" + w.Model, "provider"}, ours},
		{[]string{"models", ours + "/" + w.Model, "model"}, w.Model},
		{[]string{"models", ours + "/" + w.Model, "max_context_size"}, w.window()},
		{[]string{"default_model"}, ours + "/" + w.Model},
	} {
		if err := d.Set(kv.v, kv.path...); err != nil {
			return err
		}
	}
	if w.Info.MaxOutput > 0 {
		return d.Set(w.Info.MaxOutput, "models", ours+"/"+w.Model, "max_output_size")
	}
	return d.Delete("models", ours+"/"+w.Model, "max_output_size")
}

func stateKimi(e Env, base string) State {
	d := read(Find("kimi").Files(e).Config)
	m := str(d, "default_model")
	if rest, ok := strings.CutPrefix(m, ours+"/"); ok {
		return State{Model: rest, Gateway: atBase(str(d, "providers", ours, "base_url"), base)}
	}
	return State{Model: m}
}

// ---- Copilot CLI: providers.json (BYOK) + settings.json model ----

func copilotProviders(e Env, f Files) string {
	if p := e.env("COPILOT_PROVIDERS_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(filepath.Dir(f.Config), "providers.json")
}

func wireCopilot(w *Wiring) error {
	p, err := w.Doc(copilotProviders(w.Env, w.files))
	if err != nil {
		return err
	}
	provs := append(without(value(p, "providers"), "name", is(ours)),
		map[string]any{"name": ours, "type": "openai", "baseUrl": w.v1(), "apiKey": w.Key})
	// BYOK's limits: the window, the prompt (the window less the reply) and
	// the reply; capabilities.supports.vision its image input
	m := map[string]any{"id": w.Model, "provider": ours, "name": w.Model, "maxContextWindowTokens": w.window(),
		"maxPromptTokens": w.window(), "capabilities": map[string]any{"supports": map[string]any{"vision": w.Info.Images}}}
	if out := w.Info.MaxOutput; out > 0 {
		m["maxOutputTokens"] = out
		if out < w.window() {
			m["maxPromptTokens"] = w.window() - out
		}
	}
	models := append(without(value(p, "models"), "provider", is(ours)), m)
	if err := p.Set(provs, "providers"); err != nil {
		return err
	}
	if err := p.Set(models, "models"); err != nil {
		return err
	}
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	return d.Set(ours+"/"+w.Model, "model")
}

func stateCopilot(e Env, base string) State {
	m := str(read(Find("copilot").Files(e).Config), "model")
	rest, ok := strings.CutPrefix(m, ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok}
}

// ---- Crush: crush.json provider + large/small models ----

func crushData(e Env) string {
	base := e.env("XDG_DATA_HOME")
	if base == "" {
		base = e.home(".local", "share")
	}
	return filepath.Join(base, "crush", "crush.json")
}

// crushTokens is the reply limit Crush is told for a model whose own is not
// known: what it caps a reply at when told none (Magpie's reading).
const crushTokens = 16384

func wireCrush(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	if err := d.Set(map[string]any{"name": "Paddock", "type": "openai-compat", "base_url": w.v1(), "api_key": w.Key,
		"models": []any{map[string]any{"id": w.Model, "name": w.Model, "context_window": w.window(), "default_max_tokens": or(w.Info.MaxOutput, crushTokens),
			"can_reason": w.reasons(), "supports_attachments": w.Info.Images}}},
		"providers", ours); err != nil {
		return err
	}
	pick := map[string]any{"provider": ours, "model": w.Model}
	docs := []edit.Doc{d}
	// Crush keeps the user's picks in its data file, which wins over crush.json
	if data := crushData(w.Env); w.Env.GOOS != "windows" && exists(data) {
		dd, err := w.Doc(data)
		if err != nil {
			return err
		}
		if dd.Has("models") {
			docs = append(docs, dd)
		}
	}
	for _, x := range docs {
		for _, size := range []string{"large", "small"} {
			if err := x.Set(pick, "models", size); err != nil {
				return err
			}
		}
	}
	return nil
}

func stateCrush(e Env, base string) State {
	d := read(crushData(e))
	if d == nil || !d.Has("models", "large") {
		d = read(Find("crush").Files(e).Config)
	}
	return State{Model: str(d, "models", "large", "model"), Gateway: str(d, "models", "large", "provider") == ours}
}

// ---- Factory Droid: settings.json customModels ----

// droidTokens is the reply limit Droid is told for a model whose own is
// not known (what Paddock told it before it knew any).
const droidTokens = 16384

func wireDroid(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	id := "custom:" + ours + "/" + w.Model
	l := without(value(d, "customModels"), "id", func(s string) bool { return strings.HasPrefix(s, "custom:"+ours+"/") })
	l = append(l, map[string]any{"id": id, "model": w.Model, "displayName": "Paddock: " + w.Model, "baseUrl": w.v1(),
		"apiKey": w.Key, "provider": "generic-chat-completion-api", "maxContextLimit": w.window(),
		"maxOutputTokens": or(w.Info.MaxOutput, droidTokens), "noImageSupport": !w.Info.Images})
	if err := d.Set(l, "customModels"); err != nil {
		return err
	}
	return d.Set(id, "sessionDefaultSettings", "model")
}

func stateDroid(e Env, base string) State {
	d := read(Find("droid").Files(e).Config)
	m := str(d, "sessionDefaultSettings", "model")
	rest, ok := strings.CutPrefix(m, "custom:"+ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok}
}

// ---- Goose: a custom provider file + config.yaml ----

func gooseProvider(cfg string) string {
	return filepath.Join(filepath.Dir(cfg), "custom_providers", ours+".json")
}

func wireGoose(w *Wiring) error {
	p, err := w.Doc(gooseProvider(w.files.Config))
	if err != nil {
		return err
	}
	for k, v := range map[string]any{
		"name": ours, "engine": "openai", "display_name": "Paddock",
		"description": "Every model of Paddock's local gateway", "api_key_env": "", "base_url": w.v1(),
		"headers": map[string]any{"Authorization": "Bearer " + w.Key}, "requires_auth": false,
		"models": []any{map[string]any{"name": w.Model, "context_limit": w.window(), "reasoning": w.reasons()}}, "dynamic_models": false,
	} {
		if err := p.Set(v, k); err != nil {
			return err
		}
	}
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	if d.Has("active_provider") || d.Has("providers") { // goose's newer layout
		if err := d.Set(ours, "active_provider"); err != nil {
			return err
		}
		for k, v := range map[string]any{"enabled": true, "model": w.Model, "configured": true} {
			if err := d.Set(v, "providers", ours, k); err != nil {
				return err
			}
		}
		return nil
	}
	if err := d.Set(ours, "GOOSE_PROVIDER"); err != nil {
		return err
	}
	return d.Set(w.Model, "GOOSE_MODEL")
}

func stateGoose(e Env, base string) State {
	cfg := Find("goose").Files(e).Config
	d := read(cfg)
	p, m := str(d, "active_provider"), ""
	if p != "" {
		m = str(d, "providers", p, "model")
	} else {
		p, m = str(d, "GOOSE_PROVIDER"), str(d, "GOOSE_MODEL")
	}
	gw := false
	if p == ours {
		gw = atBase(str(read(gooseProvider(cfg)), "base_url"), base)
	}
	return State{Model: m, Gateway: gw}
}

// ---- Antigravity CLI: settings.json custom models (the env does the rest) ----

// agy lists the custom models of customModelsConfig.customModels, keyed by
// name, on modelProvider "gemini"; the endpoint and key come from
// GOOGLE_GEMINI_BASE_URL and GEMINI_API_KEY in its environment (LaunchEnv).
// Shape as magpie verified it with a real agy.
func wireAgy(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	key := ours + "/" + w.Model
	if err := d.Set("gemini", "modelProvider"); err != nil {
		return err
	}
	if err := d.Set(map[string]any{"apiProvider": "API_PROVIDER_GOOGLE_GEMINI", "modelName": w.Model},
		"customModelsConfig", "customModels", key); err != nil {
		return err
	}
	return d.Set(key, "model")
}

func stateAgy(e Env, base string) State {
	d := read(Find("agy").Files(e).Config)
	m := str(d, "model")
	rest, ok := strings.CutPrefix(m, ours+"/")
	if ok {
		m = rest
	}
	return State{Model: m, Gateway: ok && str(d, "modelProvider") == "gemini"}
}

// ---- Codewhale: config.toml named provider ----

func wireCodewhale(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	for _, kv := range [][2]string{{"provider", ours}, {"default_text_model", w.Model}} {
		if err := d.Set(kv[1], kv[0]); err != nil {
			return err
		}
	}
	for _, kv := range [][2]string{{"kind", "openai-compatible"}, {"base_url", w.v1()}, {"api_key", w.Key},
		{"model", w.Model}, {"wire", "responses"}} {
		if err := d.Set(kv[1], "providers", ours, kv[0]); err != nil {
			return err
		}
	}
	return nil
}

func stateCodewhale(e Env, base string) State {
	d := read(Find("codewhale").Files(e).Config)
	p := str(d, "provider")
	return State{Model: str(d, "default_text_model"), Gateway: p != "" && atBase(str(d, "providers", p, "base_url"), base)}
}

// ---- Pi: a provider in models.json, the default in settings.json ----

func piModels(settings string) string { return filepath.Join(filepath.Dir(settings), "models.json") }

func wirePi(w *Wiring) error {
	m, err := w.Doc(piModels(w.files.Config))
	if err != nil {
		return err
	}
	// Pi takes a model it is told no window for for 128K, and caps its
	// reply at 16384 without maxTokens
	pm := map[string]any{"id": w.Model, "contextWindow": w.window(), "reasoning": w.reasons(), "input": w.inputs()}
	if w.Info.MaxOutput > 0 {
		pm["maxTokens"] = w.Info.MaxOutput
	}
	if err := m.Set(map[string]any{"baseUrl": w.v1(), "api": "openai-completions", "apiKey": w.Key,
		"models": []any{pm}}, "providers", ours); err != nil {
		return err
	}
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	// enabledModels is Pi's Ctrl+P cycle: while it names anything, a model
	// outside it is not offered, so the gateway's joins it
	if l, ok := value(d, "enabledModels").([]any); ok {
		ref := ours + "/" + w.Model
		have := false
		for _, x := range l {
			have = have || x == ref
		}
		if !have {
			if err := d.Set(append(l, ref), "enabledModels"); err != nil {
				return err
			}
		}
	}
	if err := d.Set(ours, "defaultProvider"); err != nil {
		return err
	}
	return d.Set(w.Model, "defaultModel")
}

func statePi(e Env, base string) State {
	f := Find("pi").Files(e).Config
	d := read(f)
	m := str(d, "defaultModel")
	if str(d, "defaultProvider") != ours {
		return State{Model: m}
	}
	return State{Model: m, Gateway: atBase(str(read(piModels(f)), "providers", ours, "baseUrl"), base)}
}

// ---- Hermes Agent: providers.paddock in config.yaml, model.provider ----

func wireHermes(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		path []string
		v    any
	}{
		{[]string{"providers", ours, "base_url"}, w.v1()},
		{[]string{"providers", ours, "api_key"}, w.Key},
		{[]string{"providers", ours, "context_length"}, w.window()},
		{[]string{"model", "provider"}, ours},
		{[]string{"model", "default"}, w.Model},
	} {
		if err := d.Set(kv.v, kv.path...); err != nil {
			return err
		}
	}
	return nil
}

func stateHermes(e Env, base string) State {
	d := read(Find("hermes").Files(e).Config)
	m := str(d, "model", "default")
	if str(d, "model", "provider") != ours {
		return State{Model: m}
	}
	return State{Model: m, Gateway: atBase(str(d, "providers", ours, "base_url"), base)}
}

// ---- OpenClaw: models.providers.paddock, agents.defaults.model.primary ----
// Its schema is strict: only keys it knows are written.

func wireOpenClaw(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	om := map[string]any{"id": w.Model, "name": w.Model, "contextWindow": w.window(), "reasoning": w.reasons(), "input": w.inputs()}
	if w.Info.MaxOutput > 0 {
		om["maxTokens"] = w.Info.MaxOutput
	}
	if err := d.Set(map[string]any{"baseUrl": w.v1(), "apiKey": w.Key, "api": "openai-completions",
		"models": []any{om}}, "models", "providers", ours); err != nil {
		return err
	}
	ref := ours + "/" + w.Model
	// the model is a ref or {primary, fallbacks}: the fallbacks stay
	if _, ok := value(d, "agents", "defaults", "model").(map[string]any); ok {
		return d.Set(ref, "agents", "defaults", "model", "primary")
	}
	return d.Set(map[string]any{"primary": ref}, "agents", "defaults", "model")
}

func stateOpenClaw(e Env, base string) State {
	d := read(Find("openclaw").Files(e).Config)
	m := str(d, "agents", "defaults", "model", "primary")
	if m == "" {
		m = str(d, "agents", "defaults", "model")
	}
	rest, ok := strings.CutPrefix(m, ours+"/")
	if !ok {
		return State{Model: m}
	}
	return State{Model: rest, Gateway: atBase(str(d, "models", "providers", ours, "baseUrl"), base)}
}

// ---- Qoder CLI: providers.paddock in settings.json, model.name ----

func wireQoder(w *Wiring) error {
	d, err := w.Doc(w.files.Config)
	if err != nil {
		return err
	}
	if err := d.Set(map[string]any{"displayName": "Paddock", "protocol": "openai", "baseUrl": w.v1(), "apiKey": w.Key, "model": w.Model,
		"models": []any{map[string]any{"model": w.Model, "displayName": w.Model}}}, "providers", ours); err != nil {
		return err
	}
	return d.Set(ours+"/"+w.Model, "model", "name")
}

func stateQoder(e Env, base string) State {
	d := read(Find("qoder").Files(e).Config)
	m := str(d, "model", "name")
	rest, ok := strings.CutPrefix(m, ours+"/")
	if !ok {
		return State{Model: m}
	}
	return State{Model: rest, Gateway: atBase(str(d, "providers", ours, "baseUrl"), base)}
}

// or is a, else b when a is not positive.
func or(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}
