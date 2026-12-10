// Package subagent is the one rule for "this tool call starts a sub-agent":
// the team's tree (internal/team) and the conversation's cards
// (app/client) both ask it, so they cannot disagree.
package subagent

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Call describes a sub-agent an agent opened itself.
type Call struct {
	Type, Description, Prompt string
	// Placeholder: the input had no description yet (Description is the
	// tool call's title).
	Placeholder bool
}

// Of recognizes a tool call that runs a sub-agent: Claude Code's Task and
// Agent tools (claudeTool is _meta.claudeCode.toolName), any call whose
// input names a subagent_type or agent_type, and the spawn tools other
// agents have (spawn_agent, spawn_subagent, subagent; task and agent when
// they are given a prompt). title is the call's title, input its raw input.
func Of(title string, input json.RawMessage, claudeTool string) (Call, bool) {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	str := func(k string) string { s, _ := in[k].(string); return s }
	c := Call{Type: str("subagent_type"), Description: str("description"), Prompt: str("prompt")}
	if c.Type == "" {
		c.Type = str("agent_type")
	}
	switch claudeTool {
	case "Task", "Agent":
		if c.Type == "" {
			c.Type = "general-purpose"
		}
	}
	if c.Type == "" {
		switch strings.ToLower(strings.TrimSpace(title)) {
		case "spawn_agent", "spawn_subagent", "subagent":
			c.Type = "subagent"
		case "task", "agent":
			// Names of other things too: a sub-agent when it is given
			// the work to do.
			if c.Prompt != "" {
				c.Type = "subagent"
			}
		}
	}
	if c.Description == "" {
		c.Description, c.Placeholder = title, true
	}
	return c, c.Type != ""
}

// delegateTitle matches the title of Paddock's own delegate bus tool as the
// native drivers word an MCP tool ("paddock: delegate") and as the mock
// does ("paddock · delegate → x").
var delegateTitle = regexp.MustCompile(`(?i)^(?:paddock\s*(?::|·)\s*delegate\b|mcp__paddock__delegate$)`)

// Delegate reports whether title is Paddock's delegate bus tool: it starts
// a real session of its own, not a sub-agent inside this one.
func Delegate(title string) bool {
	return delegateTitle.MatchString(strings.TrimSpace(title))
}

// Delegated reads what a delegate call answered: the new session's id and
// the name it was started under. Both are empty when it handed the task to
// an existing teammate (its answer is a sentence).
func Delegated(output string) (session, name string) {
	var v struct {
		Session string `json:"session"`
		Started string `json:"started"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(output)), &v) != nil {
		return "", ""
	}
	return v.Session, v.Started
}

// Launched: a sub-agent call's result says only that it was sent to the
// background (Claude Code's Agent tool with run_in_background answers
// "Async agent launched successfully" at once); its work is still to come.
func Launched(result string) bool {
	return strings.HasPrefix(strings.TrimSpace(result), "Async agent launched")
}
