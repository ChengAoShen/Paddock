package agentcfg

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"paddock/internal/agentcfg/edit"
)

var kimiAgent = &Agent{
	ID: "kimi", Name: "Kimi Code", Icon: "kimi", Bin: "kimi",
	// Kimi Code 2.9.1 (2026-12-09): Paddock asks before its writes and
	// edits (WritesUnasked)
	Can:  &Can{Verified: "2.9.1", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, TeamTools: true, LibraryMCP: true, Skills: true},
	Docs: "https://www.kimi.com/code/docs/en/kimi-code-cli/", ACP: []string{"kimi", "acp"}, ACPBuiltin: true,
	// Orca (2026-12): auto update off
	MinVersion: "2.5.0", ACPEnv: map[string]string{"KIMI_CODE_NO_AUTO_UPDATE": "1"},
	// Kimi Code 2.9.1: default (manual) asks, with the ask rules its
	// wiring writes (kimiAsk), before writes and edits too, and Paddock
	// lets edits inside the workspace through in edit mode; auto asks
	// nothing (its yolo still asks before risky commands).
	Modes: &ModeMap{Ask: []string{"default"}, Edit: []string{"default"}, Plan: []string{"plan"}, Bypass: []string{"auto"}},
	// Told the tools changed, it names the new ones to the model
	// (<tools_added>) but sends their definitions only to a model it knows
	// can load tools (capabilities dynamically_loaded_tools), and a
	// conversation reloaded keeps the tools it settled on (2.9.1, seen
	// with the fake model service)
	SettledTools: true, WritesUnasked: true,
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

func init() { kimiAgent.upgrade = upgradeKimi }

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
	_, err = undoKimiAsk(d, w.man.file(w.files.Config))
	return err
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

// Kimi Code 2.9.1 approves Write and Edit by itself when every path is
// inside a git workspace (dist/main.mjs "git-cwd-write-approve"), in the
// mode "ask before changes" picks too. It has no config path, flag or
// variable that would change that for the conversations Paddock starts
// alone (KIMI_CODE_HOME moves its sign-in, sessions and state as well; a
// project's .kimi-code/config.toml is in the person's repository), so
// Paddock asks before its writes itself (WritesUnasked, agentd AskWrite).
//
// Paddock 0.0.7 and 0.0.8 instead wrote ask rules into Kimi's own
// config.toml, which made Kimi ask in the person's terminal as well, and
// replaced any ask rules they had (the list, TOML, was read as JSON, so
// none were seen). kimiPaddockAsk is that list as written, spaces left
// out; undoKimiAsk takes it out again.
const kimiPaddockAsk = `[{tool="Write"},{tool="Edit"}]`

// undoKimiAsk takes out the ask rules Paddock wrote into Kimi's config:
// only when permission.ask is still exactly that list and the wiring's
// record (f) says what was there before, which it puts back.
func undoKimiAsk(d edit.Doc, f *FileRecord) (bool, error) {
	raw, ok := d.Get("permission", "ask")
	if !ok || f == nil || strings.Join(strings.Fields(string(raw)), "") != kimiPaddockAsk {
		return false, nil
	}
	var k *KeyRecord
	for i := range f.Keys {
		if hasPrefix([]string{"permission", "ask"}, f.Keys[i].Path) {
			k = &f.Keys[i]
			break
		}
	}
	switch {
	case k == nil:
		return false, nil // not Paddock's to take out
	case k.Existed && k.Raw == "":
		return false, nil
	case k.Existed && strings.Join(strings.Fields(k.Raw), "") != kimiPaddockAsk:
		return true, d.Set(edit.Raw(k.Raw), "permission", "ask") // the person's own rules, as they were
	}
	// None before, or the same list written by Paddock wired from another
	// of its homes.
	if err := d.Delete("permission", "ask"); err != nil {
		return false, err
	}
	if tomlTableEmpty(d.Bytes(), "permission") {
		return true, d.Delete("permission") // an empty table, Paddock's
	}
	return true, nil
}

// tomlTableEmpty reports whether the table [name] holds no key.
func tomlTableEmpty(b []byte, name string) bool {
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") {
			in = strings.Join(strings.Fields(t), "") == "["+name+"]"
			continue
		}
		if in && t != "" && !strings.HasPrefix(t, "#") {
			return false
		}
	}
	return true
}

// upgradeKimi takes the ask rules of Paddock 0.0.7 and 0.0.8 out of a
// Kimi config Paddock wired, keeping a copy of the file as it was before
// (agents/kimi/config.toml.before-0.0.9, written once). Nothing else in
// the file changes.
func upgradeKimi(e Env) error {
	man, err := LoadManifest(e, "kimi")
	if err != nil || man == nil {
		return err
	}
	path := Find("kimi").Files(e).Config
	f := man.file(path)
	if f == nil {
		return nil
	}
	cur, err := edit.Read(path)
	if err != nil || cur == nil {
		return err
	}
	d, err := edit.Open(edit.TOML, cur)
	if err != nil {
		return err
	}
	if changed, err := undoKimiAsk(d, f); err != nil || !changed {
		return err
	}
	backup := filepath.Join(e.dir("kimi"), "config.toml.before-0.0.9")
	if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(backup, cur, 0o600); err != nil {
			return err
		}
	}
	out := d.Bytes()
	if err := edit.WriteAtomic(path, out); err != nil {
		return err
	}
	if f.Wrote == sum(cur) {
		f.Wrote = sum(out) // still as Paddock left it
	}
	return saveManifest(e, man)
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
