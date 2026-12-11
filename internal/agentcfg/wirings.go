package agentcfg

import (
	"encoding/json"
	"slices"
	"strings"

	"paddock/internal/agentcfg/edit"
)

// Each agent's wiring, per its docs: the gateway as a provider of its own
// named "paddock", the model picked on it. Entries other than Paddock's
// stay where they are. Each wiring is in its program's file (claude.go,
// codex.go…); the programs that have one are listed here, and what the
// wirings share is below.

const ours = "paddock"

func init() {
	for id, f := range map[string]struct {
		wire  func(*Wiring) error
		state func(Env, string) State
	}{
		"claude":      {wireClaude, stateClaude},
		"codex":       {wireCodex, stateCodex},
		"gemini":      {wireGemini, stateGemini},
		"opencode":    {wireOpenCode, stateOpenCode},
		"qwen":        {wireQwen, stateQwen},
		"kimi":        {wireKimi, stateKimi},
		"copilot":     {wireCopilot, stateCopilot},
		"crush":       {wireCrush, stateCrush},
		"droid":       {wireDroid, stateDroid},
		"goose":       {wireGoose, stateGoose},
		"antigravity": {wireAgy, stateAgy},
		"codewhale":   {wireCodewhale, stateCodewhale},
		"pi":          {wirePi, statePi},
		"hermes":      {wireHermes, stateHermes},
		"openclaw":    {wireOpenClaw, stateOpenClaw},
		"qoder":       {wireQoder, stateQoder},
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

// middle is the effort a program starts on: "medium" when offered, else
// the middle one.
func middle(efforts []string) string {
	if slices.Contains(efforts, "medium") {
		return "medium"
	}
	return efforts[(len(efforts)-1)/2]
}

// or is a, else b when a is not positive.
func or(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}
