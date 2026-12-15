package agentcfg

import (
	"path/filepath"
	"strings"
)

var openclawAgent = &Agent{
	ID: "openclaw", Name: "OpenClaw", Icon: "openclaw", Bin: "openclaw",
	Docs: "https://docs.openclaw.ai", ACP: []string{"openclaw", "acp"}, ACPBuiltin: true,
	Install: []Installer{{Via: "npm", Cmd: "npm install -g openclaw"}},
	Note:    "a personal assistant on chat apps; its ACP server is a bridge to its own gateway, so Paddock wires it to the pool and you use it from its own app",
	// openclaw acp needs the OpenClaw gateway running and paired
	GatewayOnly: true,
	Files: func(e Env) Files {
		d := e.dirEnv("OPENCLAW_STATE_DIR", ".openclaw")
		cfg := filepath.Join(d, "openclaw.json")
		if v := e.env("OPENCLAW_CONFIG_PATH"); v != "" {
			cfg = v
		}
		return Files{Config: cfg, Skills: filepath.Join(d, "skills")}
	},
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
