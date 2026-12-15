package agentcfg

import "path/filepath"

var hermesAgent = &Agent{
	ID: "hermes", Name: "Hermes Agent", Icon: "nousresearch", Bin: "hermes",
	// Hermes Agent 2026.9.24 (2026-12-09): its ACP takes the MCP
	// servers but its tool search never finds them
	Can:  &Can{Verified: "2026.9.24", Sessions: true, Approvals: true, ModelSwitch: true, Skills: true},
	Docs: "https://hermes-agent.nousresearch.com/docs/", ACP: []string{"hermes", "acp"}, ACPBuiltin: true,
	Install: []Installer{{Via: "script", OS: unix, Cmd: "curl -fsSL https://raw.githubusercontent.com/NousResearch/hermes-agent/main/scripts/install.sh | bash"}},
	Files: func(e Env) Files {
		d := e.dirEnv("HERMES_HOME", ".hermes")
		if e.GOOS == "windows" && e.env("HERMES_HOME") == "" {
			d = e.localAppData("hermes")
		}
		return Files{Config: filepath.Join(d, "config.yaml"), Instructions: filepath.Join(d, "SOUL.md"), Skills: filepath.Join(d, "skills")}
	},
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
