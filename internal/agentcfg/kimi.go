package agentcfg

import (
	"path/filepath"
	"regexp"
	"strings"

	"paddock/internal/agentcfg/edit"
)

var kimiAgent = &Agent{
	ID: "kimi", Name: "Kimi Code", Icon: "kimi", Bin: "kimi",
	// Kimi Code 2.9.1 (2026-12-09): it asks before writes and edits once
	// wired (the ask rules of kimiAsk)
	Can:  &Can{Verified: "2.9.1", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs: "https://www.kimi.com/code/docs/en/kimi-code-cli/", ACP: []string{"kimi", "acp"}, ACPNative: true,
	// Told the tools changed, it names the new ones to the model
	// (<tools_added>) but sends their definitions only to a model it knows
	// can load tools (capabilities dynamically_loaded_tools), and a
	// conversation reloaded keeps the tools it settled on (2.9.1, seen
	// with the fake model service)
	SettledTools: true,
	Install: []Installer{
		{Via: "npm", Cmd: "npm install -g @moonshot-ai/kimi-code"},
		{Via: "brew", OS: unix, Cmd: "brew install kimi-code"},
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://code.kimi.com/kimi-code/install.sh | bash"},
		{Via: "script", OS: []string{"windows"}, Cmd: "irm https://code.kimi.com/kimi-code/install.ps1 | iex"},
	},
	Files: func(e Env) Files {
		d := kimiDir(e)
		return Files{Config: filepath.Join(d, "config.toml"), Instructions: filepath.Join(d, "AGENTS.md"),
			MCP: filepath.Join(d, "mcp.json"), MCPFormat: "kimi", MCPKey: []string{"mcpServers"}, Skills: filepath.Join(d, "skills")}
	},
}

// ---- Kimi Code: config.toml provider + model table ----

// kimiModelTable finds the [models."paddock/…"] tables in Kimi's config.
var kimiModelTable = regexp.MustCompile(`(?m)^[ \t]*\[[ \t]*models[ \t]*\.[ \t]*"(paddock/[^"]+)"`)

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

func stateKimi(e Env, base string) State {
	d := read(Find("kimi").Files(e).Config)
	m := str(d, "default_model")
	if rest, ok := strings.CutPrefix(m, ours+"/"); ok {
		return State{Model: rest, Gateway: atBase(str(d, "providers", ours, "base_url"), base)}
	}
	return State{Model: m}
}

// kimiDir is the new Kimi Code's folder ($KIMI_CODE_HOME, ~/.kimi-code),
// or the old kimi-cli's ~/.kimi where only that one is there.
func kimiDir(e Env) string {
	if v := e.env("KIMI_CODE_HOME"); v != "" {
		return v
	}
	d := e.home(".kimi-code")
	if old := e.home(".kimi"); !exists(d) && exists(filepath.Join(old, "config.toml")) {
		return old
	}
	return d
}
