package agentcfg

import (
	"encoding/json"
	"fmt"

	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"paddock/internal/agentcfg/edit"
	"paddock/internal/modelinfo"
)

// Each agent's wiring, per its docs: the gateway as a provider of its own
// named "paddock", the model picked on it. Entries other than Paddock's
// stay where they are.

const ours = "paddock"

// kimiModelTable finds the [models."paddock/…"] tables in Kimi's config.
var kimiModelTable = regexp.MustCompile(`(?m)^[ \t]*\[[ \t]*models[ \t]*\.[ \t]*"(paddock/[^"]+)"`)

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
	v2 := OpenCodeV2(w.Version, d)
	models := map[string]any{w.Model: openCodeModel(w, v2)}
	for _, o := range w.others() {
		models[o.Model] = openCodeModel(o, v2)
	}
	if v2 {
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

// openCodeModel is one model of OpenCode's paddock provider.
func openCodeModel(w *Wiring, v2 bool) map[string]any {
	// limit: the window and the reply limit, which OpenCode compacts by
	m := map[string]any{"name": w.Model, "limit": map[string]any{"context": w.window(), "output": w.Info.MaxOutput}}
	if v2 {
		// 2.x (verified with 2.4.6, packages/schema/src/config/provider.ts):
		// no output limit falls back to its own 32K; the input kinds and
		// reasoning are capabilities, and "modalities" / "reasoning" are
		// dropped without a word. Without reasoning it takes every model
		// to reason and sends an effort, so one is declared only when the
		// efforts are known.
		if w.Info.MaxOutput <= 0 {
			m["limit"] = map[string]any{"context": w.window()}
		}
		c := map[string]any{"input": w.inputs(), "output": []string{"text"}}
		if w.reasons() {
			c["reasoning"] = map[string]any{"supported": true, "effort": w.Info.Efforts}
		}
		m["capabilities"] = c
	} else {
		// 1.x (verified with opencode-ai 1.19.6): modalities, reasoning
		if w.Info.Images {
			m["modalities"] = map[string]any{"input": w.inputs(), "output": []string{"text"}}
		}
		if w.reasons() {
			m["reasoning"] = true
		}
	}
	return m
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
		models := []any{qwen1Model(w)}
		for _, o := range w.others() {
			models = append(models, qwen1Model(o))
		}
		if err := d.Set(map[string]any{"baseUrl": w.v1(), "apiKey": w.Key, "model": w.Model,
			"models": models}, "providers", ours); err != nil {
			return err
		}
		return d.Set(ours+"/"+w.Model, "model", "name")
	}
	l := without(value(d, "modelProviders", "openai"), "envKey", is(qwenKeyEnv))
	l = append(l, qwen0Model(w))
	for _, o := range w.others() {
		l = append(l, qwen0Model(o))
	}
	if err := d.Set(l, "modelProviders", "openai"); err != nil {
		return err
	}
	if err := d.Set(w.Key, "env", qwenKeyEnv); err != nil {
		return err
	}
	return d.Set(w.Model, "model", "name")
}

// qwen1Model is one model of Qwen Code 1.x's paddock provider (verified
// with 1.0.0-preview.2): a model's reply limit is maxOutputTokens (32000
// without it); reasoning is off unless capabilities.thinking says it takes
// efforts.
func qwen1Model(w *Wiring) map[string]any {
	caps := map[string]any{"vision": w.Info.Images}
	if w.reasons() {
		caps["thinking"] = map[string]any{"modes": []string{"enabled"}, "supportsEffort": true,
			"supportedEffortLevels": w.Info.Efforts, "requiresBudgetForEnabled": false}
	}
	pm := map[string]any{"model": w.Model, "displayName": w.Model, "contextWindow": w.window(), "capabilities": caps}
	if w.Info.MaxOutput > 0 {
		pm["maxOutputTokens"] = w.Info.MaxOutput
	}
	return pm
}

// qwen0Model is one of Qwen Code 0.x's openai models (verified with
// 0.29.7): the reply limit is samplingParams (8192-32000 by its own guess
// without it), image input modalities.image (an image is sent as text for
// a model it does not know; one it knows by name it keeps), efforts
// capabilities.reasoning.
func qwen0Model(w *Wiring) map[string]any {
	gen := map[string]any{"contextWindowSize": w.window()}
	if w.Info.Images {
		gen["modalities"] = map[string]any{"image": true}
	}
	if w.Info.MaxOutput > 0 {
		gen["samplingParams"] = map[string]any{"max_tokens": w.Info.MaxOutput}
	}
	pm := map[string]any{"id": w.Model, "name": w.Model, "baseUrl": w.v1(), "envKey": qwenKeyEnv, "generationConfig": gen}
	if w.reasons() {
		pm["capabilities"] = map[string]any{"reasoning": map[string]any{"profile": "openai-effort",
			"efforts": w.Info.Efforts, "defaultEffort": middle(w.Info.Efforts)}}
	}
	return pm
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
	// provider first, then the models, then the default.
	// "openai", not "kimi": the kimi type sends Moonshot's own "thinking"
	// field, which the gateway passes on as it is, while the openai type
	// sends reasoning_effort, which the gateway translates for every
	// vendor (verified with kimi-code 2.9.1)
	for _, kv := range [][2]any{{"type", "openai"}, {"base_url", w.v1()}, {"api_key", w.Key}} {
		if err := d.Set(kv[1], "providers", ours, kv[0].(string)); err != nil {
			return err
		}
	}
	keep := map[string]bool{}
	for _, x := range append([]*Wiring{w}, w.others()...) {
		keep[ours+"/"+x.Model] = true
		if err := kimiModel(d, x); err != nil {
			return err
		}
	}
	if err := d.Set(ours+"/"+w.Model, "default_model"); err != nil {
		return err
	}
	// Models of earlier wirings no longer in the pool: their tables would
	// stay in Kimi's model list, pointing at the pool with facts nobody
	// updates.
	for _, m := range kimiModelTable.FindAllSubmatch(d.Bytes(), -1) {
		if old := string(m[1]); !keep[old] {
			if err := d.Delete("models", old); err != nil {
				return err
			}
		}
	}
	return kimiAsk(d)
}

// kimiModel writes the [models."paddock/…"] table of one model. Kimi turns
// image input and thinking on only for a model that declares them
// (capabilities; support_efforts, default_effort): verified with
// kimi-code 2.9.1, dist/main.mjs's model schema.
func kimiModel(d edit.Doc, w *Wiring) error {
	key := ours + "/" + w.Model
	for _, kv := range [][2]any{{"provider", ours}, {"model", w.Model}, {"max_context_size", w.window()}} {
		if err := d.Set(kv[1], "models", key, kv[0].(string)); err != nil {
			return err
		}
	}
	caps := []string{"tool_use"}
	if w.Info.Images {
		caps = append(caps, "image_in")
	}
	opt := map[string]any{"capabilities": caps}
	if w.reasons() {
		caps = append(caps, "thinking")
		opt["capabilities"] = caps
		opt["support_efforts"] = w.Info.Efforts
		opt["default_effort"] = middle(w.Info.Efforts)
		// Switched to from a model without efforts, the session's thinking
		// is off, which Kimi refuses for a model that declares efforts but
		// no off effort ("off-needs-offeffort", 2.9.1): the gateway takes
		// "none" as reasoning off.
		opt["off_effort"] = "none"
	}
	if w.Info.MaxOutput > 0 {
		opt["max_output_size"] = w.Info.MaxOutput
	}
	for _, k := range []string{"capabilities", "support_efforts", "default_effort", "off_effort", "max_output_size"} {
		var err error
		if v, ok := opt[k]; ok {
			err = d.Set(v, "models", key, k)
		} else {
			err = d.Delete("models", key, k)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// kimiAsk makes Kimi ask before it writes or edits a file. In its default
// (manual) mode Kimi approves Write and Edit by itself when every path is
// inside a git workspace (2.9.1, dist/main.mjs "git-cwd-write-approve"),
// so Paddock's "ask before changes" did not ask; a user rule "ask" comes
// before that step (and before yolo; not before auto, Paddock's bypass).
// Paddock answers by the session's mode: edits inside the workspace go
// through by themselves in edit mode. The person's own rules stay.
func kimiAsk(d edit.Doc) error {
	rules, _ := value(d, "permission", "ask").([]any)
	have := map[string]bool{}
	for _, r := range rules {
		if m, ok := r.(map[string]any); ok && len(m) == 1 {
			if t, ok := m["tool"].(string); ok {
				have[t] = true
			}
		}
	}
	n := len(rules)
	for _, t := range []string{"Write", "Edit"} {
		if !have[t] {
			rules = append(rules, map[string]any{"tool": t})
		}
	}
	if len(rules) == n {
		return nil
	}
	return d.Set(rules, "permission", "ask")
}

// middle is the effort a program starts on: "medium" when offered, else
// the middle one.
func middle(efforts []string) string {
	if slices.Contains(efforts, "medium") {
		return "medium"
	}
	return efforts[(len(efforts)-1)/2]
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
	models := append(without(value(p, "models"), "provider", is(ours)), copilotModel(w))
	for _, o := range w.others() {
		models = append(models, copilotModel(o))
	}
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

// copilotModel is one BYOK model of the paddock provider. BYOK's limits:
// the window, the prompt (the window less the reply) and the reply;
// capabilities.supports.vision its image input, and .reasoning_effort (a
// list) the efforts it offers. Verified with Copilot CLI 1.0.123 without a
// GitHub sign-in: the window it holds a conversation to is maxPromptTokens.
func copilotModel(w *Wiring) map[string]any {
	sup := map[string]any{"vision": w.Info.Images}
	if w.reasons() {
		sup["reasoning_effort"] = w.Info.Efforts
	}
	m := map[string]any{"id": w.Model, "provider": ours, "name": w.Model, "maxContextWindowTokens": w.window(),
		"maxPromptTokens": w.window(), "capabilities": map[string]any{"supports": sup}}
	if out := w.Info.MaxOutput; out > 0 {
		m["maxOutputTokens"] = out
		if out < w.window() {
			m["maxPromptTokens"] = w.window() - out
		}
	}
	return m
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

// crushData is the file Crush keeps the user's picks in (Crush 0.105.0,
// internal/config/load.go GlobalConfigData).
func crushData(e Env) string {
	if v := e.env("CRUSH_GLOBAL_DATA"); v != "" {
		return filepath.Join(v, "crush.json")
	}
	base := e.env("XDG_DATA_HOME")
	if base == "" && e.GOOS == "windows" {
		base = e.localAppData()
	} else if base == "" {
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
	// Crush sends a reasoning effort only for a model that lists its
	// levels (verified with Crush 0.105.0, which rewrites these older key
	// names into its newer "reasoning" object itself and reads either)
	m := map[string]any{"id": w.Model, "name": w.Model, "context_window": w.window(), "default_max_tokens": or(w.Info.MaxOutput, crushTokens),
		"can_reason": w.reasons(), "supports_attachments": w.Info.Images}
	if w.reasons() {
		m["reasoning_levels"] = w.Info.Efforts
		m["default_reasoning_effort"] = middle(w.Info.Efforts)
	}
	if err := d.Set(map[string]any{"name": "Paddock", "type": "openai-compat", "base_url": w.v1(), "api_key": w.Key,
		"models": []any{m}}, "providers", ours); err != nil {
		return err
	}
	pick := map[string]any{"provider": ours, "model": w.Model}
	docs := []edit.Doc{d}
	// Crush keeps the user's picks in its data file, which wins over crush.json
	if data := crushData(w.Env); exists(data) {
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
	m := map[string]any{"id": id, "model": w.Model, "displayName": "Paddock: " + w.Model, "baseUrl": w.v1(),
		"apiKey": w.Key, "provider": "generic-chat-completion-api", "maxContextLimit": w.window(),
		"maxOutputTokens": or(w.Info.MaxOutput, droidTokens), "noImageSupport": !w.Info.Images}
	// Droid gives a custom model without reasoningEffort no efforts at all
	// (verified with droid 1.30.0: with one it offers off…high and sends
	// reasoning_effort)
	if w.reasons() {
		m["reasoningEffort"] = middle(w.Info.Efforts)
	}
	l = append(l, m)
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
	// supports_vision (an optional bool) is read before Goose's own
	// catalog, so it is written only when Paddock knows; "reasoning" is
	// read only by `goose configure` (verified with goose 1.62.0,
	// crates/oi-kit-provider-types/src/base.rs)
	gms := []any{gooseModel(w)}
	for _, o := range w.others() {
		gms = append(gms, gooseModel(o))
	}
	for k, v := range map[string]any{
		"name": ours, "engine": "openai", "display_name": "Paddock",
		"description": "Every model of Paddock's local gateway", "api_key_env": "", "base_url": w.v1(),
		"headers": map[string]any{"Authorization": "Bearer " + w.Key}, "requires_auth": false,
		"models": gms, "dynamic_models": false,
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

func gooseModel(w *Wiring) map[string]any {
	gm := map[string]any{"name": w.Model, "context_limit": w.window(), "reasoning": w.reasons()}
	if w.Info.Images {
		gm["supports_vision"] = true
	}
	return gm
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
	// the window per model (128K without it, unless a catalog knows the
	// model); verified with Codewhale 0.10.4, docs/CONFIGURATION.md "Custom
	// OpenAI-Compatible Gateways": `/context json` shows it as configured
	return d.Set(map[string]any{w.Model: w.window()}, "providers", ours, "model_context_windows")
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
	pms := []any{piModel(w)}
	for _, o := range w.others() {
		pms = append(pms, piModel(o))
	}
	// compat.sendSessionAffinityHeaders: Pi names its session in
	// x-session-affinity, which the gateway's routing log keeps (verified
	// with Pi 1.8.0, pi-ai/dist/api/openai-completions.js; every key here
	// is in its models.json schema)
	if err := m.Set(map[string]any{"baseUrl": w.v1(), "api": "openai-completions", "apiKey": w.Key,
		"compat": map[string]any{"sendSessionAffinityHeaders": true}, "models": pms}, "providers", ours); err != nil {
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
	if err := d.Set(w.Model, "defaultModel"); err != nil {
		return err
	}
	return piAsk(w, d)
}

// piAskJS is a Pi extension that asks before Pi writes, edits or runs a
// command, in a Paddock session only (PADDOCK_SESSION, which agentd sets
// and pi-acp passes on): Pi has no approvals of its own, and pi-acp turns
// an extension's confirm into session/request_permission (pi-acp 0.0.35,
// handleExtensionConfirm). Pi on its own, in a terminal, is unchanged.
const piAskJS = `// Written by Paddock: asks before Pi writes, edits or runs a command,
// in a Paddock session only.
export default function (pi) {
	if (!process.env.PADDOCK_SESSION) return;
	pi.on("tool_call", async (event, ctx) => {
		const t = event.toolName;
		if ((t !== "write" && t !== "edit" && t !== "bash") || !ctx.hasUI) return undefined;
		const i = event.input || {};
		const title = t === "bash" ? "Run " + String(i.command || "") : (t === "write" ? "Write " : "Edit ") + String(i.path || "");
		const ok = await ctx.ui.confirm(title.slice(0, 300), JSON.stringify(i).slice(0, 4000));
		return ok ? undefined : { block: true, reason: "Not allowed" };
	});
}
`

// piAsk puts the asking extension in Paddock's folder and names it in
// Pi's settings (extensions), where a restore takes it out again.
func piAsk(w *Wiring, d edit.Doc) error {
	if w.Env.Paddock == "" {
		return nil
	}
	p := filepath.Join(w.Env.Paddock, "agents", "pi", "paddock-ask.js")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(piAskJS), 0o644); err != nil {
		return err
	}
	l, _ := value(d, "extensions").([]any)
	if slices.Contains(l, any(p)) {
		return nil
	}
	return d.Set(append(l, p), "extensions")
}

func piModel(w *Wiring) map[string]any {
	pm := map[string]any{"id": w.Model, "contextWindow": w.window(), "reasoning": w.reasons(), "input": w.inputs()}
	if w.Info.MaxOutput > 0 {
		pm["maxTokens"] = w.Info.MaxOutput
	}
	return pm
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
	// The window per model: a provider's context_length is every model's
	// of the provider, and Hermes offers all of the gateway's (taking the
	// others' windows from its /v1/models). Verified with Hermes 1.0.0,
	// hermes_cli/config_providers.py; supports_vision per model,
	// agent/image_routing.py.
	pm := map[string]any{"context_length": w.window()}
	if w.Info.Images {
		pm["supports_vision"] = true
	}
	if err := d.Delete("providers", ours, "context_length"); err != nil {
		return err
	}
	for _, kv := range []struct {
		path []string
		v    any
	}{
		{[]string{"providers", ours, "base_url"}, w.v1()},
		{[]string{"providers", ours, "api_key"}, w.Key},
		{[]string{"providers", ours, "models"}, hermesModels(w, pm)},
		{[]string{"model", "provider"}, ours},
		{[]string{"model", "default"}, w.Model},
	} {
		if err := d.Set(kv.v, kv.path...); err != nil {
			return err
		}
	}
	return nil
}

// hermesModels are the paddock provider's models: the wired one's facts
// (pm), and the window of each of the pool's others.
func hermesModels(w *Wiring, pm map[string]any) map[string]any {
	out := map[string]any{w.Model: pm}
	for _, o := range w.others() {
		m := map[string]any{"context_length": o.window()}
		if o.Info.Images {
			m["supports_vision"] = true
		}
		out[o.Model] = m
	}
	return out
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
	// The window, reply limit and capabilities per model (128K, no images
	// and no thinking without them; refused on the provider). Read from
	// qodercli 1.1.108's provider validator only: it runs no prompt
	// without a signed-in Qoder account that allows BYOK.
	// (Thinking is left out: its effort names are a closed list a model's
	// may not fit, and a refused model drops the whole provider.)
	qm := map[string]any{"model": w.Model, "displayName": w.Model, "contextWindow": w.window(),
		"capabilities": map[string]any{"tools": true, "vision": w.Info.Images}}
	if w.Info.MaxOutput > 0 {
		qm["maxOutputTokens"] = w.Info.MaxOutput
	}
	if err := d.Set(map[string]any{"displayName": "Paddock", "protocol": "openai", "baseUrl": w.v1(), "apiKey": w.Key, "model": w.Model,
		"models": []any{qm}}, "providers", ours); err != nil {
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
