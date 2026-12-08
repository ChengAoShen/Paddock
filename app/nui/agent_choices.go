package nui

import "strings"

// BypassWord is Paddock's bypass mode as its pills and signs name it in
// English, capitalised as the other modes are; Chinese says 免审批
// (Bypass). The id stays "bypass".
const BypassWord = "Bypass"

// Bypass is BypassWord in the page's language.
func Bypass() string { return T(BypassWord) }

// agentChoices are the effort levels and permission modes agents name, by
// the value they use (lower case, with no dashes or spaces), each with the
// English label the translation table has. Only the display goes through
// them: what is sent stays the agent's id.
var agentChoices = map[string]string{
	// Effort.
	"minimal": "minimal", "low": "low", "medium": "medium", "high": "high",
	"xhigh": "extra high", "max": "max", "ultra": "ultra",
	// Modes.
	"default": "Default", "ask": "Ask", "acceptedits": "Accept edits", "plan": "Plan only", "planmode": "Plan only",
	"auto": "Auto", "bypass": "Bypass", "bypasspermissions": "Bypass permissions", "dontask": "Don't ask",
	"readonly": "Read-only", "workspacewrite": "Workspace access", "agent": "Auto review",
	"agentfullaccess": "Full access", "fullaccess": "Full access", "approve": "Approve", "smartapprove": "Smart approve",
}

func choiceKey(s string) string {
	return strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(s)))
}

// AgentChoice is the name of an effort level or permission mode an agent
// reports, for display: in a Chinese UI the known ones (by id, else by the
// name the agent gives) in Chinese, any other as the agent gives it; in
// English always as the agent gives it (name, else value).
func AgentChoice(value, name string) string {
	shown := name
	if shown == "" {
		shown = value
	}
	if Lang() != "zh" {
		return shown
	}
	for _, k := range []string{value, name} {
		if en, ok := agentChoices[choiceKey(k)]; ok && k != "" {
			return T(en)
		}
	}
	return shown
}
