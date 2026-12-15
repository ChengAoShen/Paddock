package agentcfg

import "path/filepath"

var gooseAgent = &Agent{
	ID: "goose", Name: "Goose", Icon: "goose", Bin: "goose",
	// Goose 1.62.0 (2026-12-09): its ACP sends no diff content
	Can:  &Can{Verified: "1.62.0", Sessions: true, Approvals: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs: "https://goose-docs.ai/docs/", ACP: []string{"goose", "acp"}, ACPBuiltin: true, ToolsChanged: true,
	// Its modes are auto (runs everything), approve and smart_approve: the
	// guess found none for "ask before changes" and left it on auto
	// (Goose 1.62).
	Modes: &ModeMap{Ask: []string{"approve"}, Edit: []string{"smart_approve"}, Bypass: []string{"auto"}},
	Install: []Installer{
		{Via: "brew", OS: unix, Cmd: "brew install block-goose-cli"},
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://github.com/aaif-goose/goose/releases/download/stable/download_cli.sh | CONFIGURE=false bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "Invoke-WebRequest -Uri https://raw.githubusercontent.com/aaif-goose/goose/main/download_cli.ps1 -OutFile $env:TEMP\\download_cli.ps1; & $env:TEMP\\download_cli.ps1"},
	},
	Files: func(e Env) Files {
		cfg := gooseConfig(e)
		return Files{Config: cfg, Instructions: filepath.Join(filepath.Dir(cfg), ".goosehints"),
			MCP: cfg, MCPFormat: "goose", MCPKey: []string{"extensions"},
			// Goose reads skills from the shared ~/.agents/skills
			Skills: e.home(".agents", "skills")}
	},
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

func gooseConfig(e Env) string {
	if e.GOOS == "windows" {
		return e.appData("Block", "goose", "config", "config.yaml")
	}
	return e.xdg("goose", "config.yaml")
}
