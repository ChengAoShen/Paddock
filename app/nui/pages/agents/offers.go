package agents

import (
	"paddock/app/client"
	"paddock/app/nui"
)

// ── What the agent offers ───────────────────────────────────

// knownModes and knownEfforts stand in until a session of the agent has
// run and reported its own (Program.Reported): Claude Code's and Codex's
// are those of Paddock's drivers of them.
var knownModes = map[string][][2]string{
	"claude": {{"default", "Ask before changes"}, {"acceptEdits", "Accept edits"}, {"plan", "Plan only"}, {"auto", "Auto"}, {"bypassPermissions", "Bypass"}},
	"codex":  {{"read-only", "Read only"}, {"auto", "Auto"}, {"agent", "Auto review"}, {"full-access", "Full access"}},
	// From the programs' documentation (GOOSE_MODE; agy --mode).
	"goose":       {{"auto", "Auto"}, {"approve", "Approve"}, {"smart_approve", "Smart approve"}},
	"antigravity": {{"accept-edits", "Accept edits"}, {"auto", "Auto"}, {"plan", "Plan only"}},
}

var knownEfforts = map[string][]string{
	"claude": {"low", "medium", "high", "xhigh", "max"},
	"codex":  {"low", "medium", "high", "xhigh", "max", "ultra"},
	// agy --effort: "low through max, depending on the model".
	"antigravity": {"low", "medium", "high", "max"},
}

// modesOf are the agent's own modes (id, label): as it last reported
// them, else the ones Paddock knows.
func modesOf(pr client.Program) [][2]string {
	if r := pr.Reported; r != nil && len(r.Modes) > 0 {
		out := make([][2]string, 0, len(r.Modes))
		for _, m := range r.Modes {
			name := m.Name
			if name == "" {
				name = m.ID
			}
			out = append(out, [2]string{m.ID, name})
		}
		return out
	}
	return knownModes[pr.ID]
}

// effortsOf are the agent's effort levels (id, label): its reported
// effort option's, else the ones it takes at launch, else the known ones.
func effortsOf(pr client.Program) [][2]string {
	if r := pr.Reported; r != nil {
		if o, ok := client.EffortOption(r.Options); ok && len(o.Choices) > 0 {
			out := make([][2]string, 0, len(o.Choices))
			for _, ch := range o.Choices {
				if ch.Value != "default" {
					out = append(out, [2]string{ch.Value, ch.Name})
				}
			}
			return out
		}
	}
	ids := pr.Tunable.Efforts
	if len(ids) == 0 {
		ids = knownEfforts[pr.ID]
	}
	out := make([][2]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, [2]string{id, effortLabel(id)})
	}
	return out
}

// effortLabel is an effort level in the pages' language.
func effortLabel(id string) string {
	switch id {
	case "minimal":
		return nui.T("minimal")
	case "low":
		return nui.T("low")
	case "medium":
		return nui.T("medium")
	case "high":
		return nui.T("high")
	case "xhigh":
		return nui.T("extra high")
	case "max":
		return nui.T("max")
	case "ultra":
		return nui.T("ultra")
	}
	return id
}

// takes is whether program pr takes extra directories and instructions.
func takes(pr client.Program) (dirs, prompt bool) {
	return pr.Tunable.Dirs || pr.Reported.Has("additionalDirectories"), pr.Tunable.Instructions || pr.Reported.Has("systemPrompt")
}
