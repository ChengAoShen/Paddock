package agentcfg

import (
	"strconv"
	"strings"

	"paddock/internal/modelinfo"
)

// What each program is told of the pool's models, in its own words, from
// the facts the gateway lists (modelinfo). Codex's model catalog is
// codexcat's; the programs wired through their own config files take the
// facts of the one model they are wired to (wirings.go, Target.Info).

// Claude Code knows the windows of Anthropic's models by their names.
// Any other model it is handed (codex/gpt-6-luna, group/auto) it takes
// for a window of CLAUDE_CODE_MAX_CONTEXT_TOKENS, 200K without it, one
// value for every such model; since 2.1.340 it holds a conversation to
// that window itself ("Claude Code doesn't recognize the model …, so it
// assumes a context window of …; set CLAUDE_CODE_MAX_CONTEXT_TOKENS to its
// real window", its own message). Each model's auto-compact window it
// takes from modelSettings.<id>.autoCompactWindow, the id as it was handed
// it, lowercased, a number from 100000 to 1000000 (Magpie's reading of
// 2.1.296–2.1.316, claude_budget.go). So a pool session is told the
// largest window of the pool's other models, and each model below what
// Claude Code would take it for compacts at its own.
const (
	claudeContextEnv = "CLAUDE_CODE_MAX_CONTEXT_TOKENS"
	claudeCompactMin = 100000
	claudeCompactMax = 1000000
)

// ClaudeFacts are the settings that tell a pool session of Claude Code on
// model the windows of the pool's models (list, as the gateway lists
// them). An auto-compact window below 100K cannot be told: a session
// started on such a model is told its window as the one of every model
// (so it compacts in time, and any other model early); a model below 100K
// switched to later compacts at 100K.
func ClaudeFacts(list []modelinfo.Listed, model string) Overrides {
	top := 0
	for _, l := range list {
		if !modelinfo.ClaudeNamed(l.ID) {
			top = max(top, l.Info().WindowOr())
		}
	}
	top = min(top, claudeCompactMax)
	if in, ok := modelinfo.Find(list, model); ok && !modelinfo.ClaudeNamed(model) && in.WindowOr() < claudeCompactMin {
		top = in.WindowOr()
	}
	per := map[string]any{}
	for _, l := range list {
		assumed := top
		if modelinfo.ClaudeNamed(l.ID) {
			if l.Window <= 0 {
				continue // Claude Code knows it
			}
			assumed = modelinfo.Of("claude", l.ID).Window
		}
		id := strings.ToLower(strings.TrimSuffix(l.ID, "[1m]"))
		if w := l.Info().WindowOr(); w < assumed {
			per[id] = map[string]any{"autoCompactWindow": clamp(w, claudeCompactMin, claudeCompactMax)}
		}
	}
	var o Overrides
	if top > 0 {
		o.ClaudeEnv = map[string]string{claudeContextEnv: strconv.Itoa(top)}
	}
	if len(per) > 0 {
		o.ClaudeSettings = map[string]any{"modelSettings": per}
	}
	return o
}
