package providers

import "strings"

// ClaudeWindow is the context window of a Claude model run through Claude
// Code, as its documentation tells it (claude_caps.go): 1M for a model that
// has it natively and for a [1m] variant, else 200K.
func ClaudeWindow(model string) int {
	if strings.HasSuffix(model, "[1m]") || claudeLong(model, "") == longNative {
		return 1000000
	}
	return 200000
}

// ClaudeEfforts are the efforts Claude Code's --effort takes (ClaudeEffort).
var ClaudeEfforts = []string{"low", "medium", "high", "xhigh", "max"}
