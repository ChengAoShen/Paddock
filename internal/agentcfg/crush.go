package agentcfg

import (
	"path/filepath"

	"paddock/internal/agentcfg/edit"
)

var crushAgent = &Agent{
	ID: "crush", Name: "Crush", Icon: "crush", Bin: "crush",
	// Crush 0.105.0 (2026-12-09): no ACP; wired, and given the library
	Can:  &Can{Verified: "0.105.0", LibraryMCP: true},
	Docs: "https://crush.charm.land/",
	// no ACP in Crush itself; it is listed for wiring and the library
	Install: []Installer{
		{Via: "brew", OS: unix, Cmd: "brew install charmbracelet/tap/crush"},
		{Via: "winget", OS: []string{"windows"}, Cmd: "winget install charmbracelet.crush"},
		{Via: "npm", Cmd: "npm install -g @charmland/crush"},
	},
	Note: "no ACP server yet",
	Files: func(e Env) Files {
		// ~/.config on every OS (%LOCALAPPDATA%\crush is its data
		// file, crushData): Crush 0.105.0, internal/config/load.go GlobalConfig
		cfg := e.xdg("crush", "crush.json")
		if v := e.env("CRUSH_GLOBAL_CONFIG"); v != "" {
			cfg = filepath.Join(v, "crush.json")
		}
		return Files{Config: cfg, Instructions: e.xdg("crush", "CRUSH.md"),
			MCP: cfg, MCPFormat: "crush", MCPKey: []string{"mcp"},
			Skills: filepath.Join(filepath.Dir(cfg), "skills"), SkillsAlso: "claude"}
	},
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
