package agentcfg

import (
	"os"
	"path/filepath"
	"slices"

	"paddock/internal/agentcfg/edit"
)

var piAgent = &Agent{
	// Pi (earendil-works/pi): ACP through the pi-acp adapter, which runs
	// `pi --mode rpc`; providers in models.json, the default in settings.json
	ID: "pi", Name: "Pi", Icon: "pi", Bin: "pi",
	// Pi 1.8.0 with pi-acp 0.0.35 (2026-12-09): no MCP; it asks before
	// writes, edits and commands once wired (the extension of piAsk),
	// but in edit mode too: pi-acp's question names no file
	Can: &Can{Verified: "1.8.0", Sessions: true, Approvals: true, Diffs: true, ModelSwitch: true, Skills: true, EditsAsk: true},
	// The installed pi-acp when there is one; else npx, pinned to the
	// version checked with Pi 1.8 (unpinned, npx fetches the newest at
	// every start).
	Docs: "https://pi.dev", ACP: []string{"npx", "-y", "pi-acp@0.0.35"}, ACPBin: "pi-acp",
	Install: []Installer{
		{Via: "script", OS: unix, Cmd: "curl -fsSL https://pi.dev/install.sh | sh"},
		{Via: "npm", Cmd: "npm install -g --ignore-scripts @earendil-works/pi-coding-agent pi-acp@0.0.35"},
	},
	Files: func(e Env) Files {
		d := e.dirEnv("PI_CODING_AGENT_DIR", ".pi", "agent")
		return Files{Config: filepath.Join(d, "settings.json"), Instructions: filepath.Join(d, "AGENTS.md"), Skills: filepath.Join(d, "skills")}
	},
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
	// the extension written where Paddock's home was before it moved
	// (~/.config/paddock, 0.0.8) gives way: Pi would load it twice
	l = slices.DeleteFunc(slices.Clone(l), func(v any) bool {
		s, _ := v.(string)
		return filepath.Base(s) == "paddock-ask.js" && filepath.Base(filepath.Dir(s)) == "pi"
	})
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
