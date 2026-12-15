package agentcfg

import (
	"path/filepath"
	"strings"
)

var qoderAgent = &Agent{
	ID: "qoder", Name: "Qoder CLI", Icon: "qoder", Bin: "qodercli",
	Docs: "https://docs.qoder.com/cli", ACP: []string{"qodercli", "--acp"}, ACPBuiltin: true,
	// qodercli runs only on Qoder's own models, after its own login
	SignIn:  "a Qoder account (run qodercli and use /login)",
	Install: []Installer{{Via: "npm", Cmd: "npm install -g @qoder-ai/qodercli"}},
	Files: func(e Env) Files {
		d := e.dirEnv("QODER_CONFIG_DIR", ".qoder")
		return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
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
