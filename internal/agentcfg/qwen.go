package agentcfg

import (
	"path/filepath"
	"strings"

	"paddock/internal/agentcfg/edit"
)

var qwenAgent = &Agent{
	ID: "qwen", Name: "Qwen Code", Icon: "qwen", Bin: "qwen",
	// Qwen Code 0.29.7 (2026-12-09)
	Can:  &Can{Verified: "0.29.7", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs: "https://qwenlm.github.io/qwen-code-docs/", ACP: []string{"qwen", "--acp"}, ACPBuiltin: true, LazyTools: true,
	TUI: &TUI{Command: "qwen", Resume: []string{"--resume", "{session}"}, Model: []string{"--model", "{model}"}},
	Install: []Installer{
		{Via: "npm", Cmd: "npm install -g @qwen-code/qwen-code"},
		{Via: "brew", OS: unix, Cmd: "brew install qwen-code"},
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.ps1 | iex"},
	},
	Files: func(e Env) Files {
		d := e.dirEnv("QWEN_HOME", ".qwen")
		cfg := filepath.Join(d, "settings.json")
		return Files{Config: cfg, Instructions: filepath.Join(d, "QWEN.md"),
			MCP: cfg, MCPFormat: "gemini", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
	},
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
	if err := quietQwen(d); err != nil {
		return err
	}
	return d.Set(w.Model, "model", "name")
}

// qwenQuiet are the settings behind Qwen Code 0.x's own requests to the
// model after a turn (read in 0.29.7's bundle, all on unless false):
// memories extracted from the conversation, their consolidation, and a
// suggested next prompt. A session Paddock drives uses none of them and
// each is spent from the pool.
var qwenQuiet = [][]string{
	{"memory", "enableManagedAutoMemory"},
	{"memory", "enableManagedAutoDream"},
	{"ui", "enableFollowupSuggestions"},
}

// quietQwen turns those off, also where the file had one on: it is the
// file of a session through the pool, and restore puts the file back.
func quietQwen(d edit.Doc) error {
	for _, path := range qwenQuiet {
		if err := d.Set(false, path...); err != nil {
			return err
		}
	}
	return nil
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
