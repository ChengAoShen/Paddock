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
// input names a subagent_type or agent_type, the spawn tools other agents
// have (spawn_agent, spawn_subagent, subagent; task and agent when they
// are given a prompt), and Antigravity's: invoke_subagent (its input has
// TypeName, Role and Prompt) and swarm when its action adds an agent.
// title is the call's title, input its raw input.
func Of(title string, input json.RawMessage, claudeTool string) (Call, bool) {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	str := func(keys ...string) string {
		for _, k := range keys {
			if s, _ := in[k].(string); s != "" {
				return s
			}
		}
		return ""
	}
	c := Call{Type: str("subagent_type", "agent_type"), Description: str("description"), Prompt: str("prompt", "Prompt")}
	// Antigravity names the fields its own way; a TypeName alone may be
	// another tool's, so it counts with the work to do.
	typeName, role := str("TypeName", "typeName"), str("Role", "role")
	if c.Type == "" && typeName != "" && c.Prompt != "" {
		c.Type = typeName
	}
	switch claudeTool {
	case "Task", "Agent":
		if c.Type == "" {
			c.Type = "general-purpose"
		}
	}
	if c.Type == "" {
		switch toolName(title) {
		case "spawn_agent", "spawn_subagent", "subagent":
			c.Type = "subagent"
		case "invoke_subagent":
			c.Type = firstOf(typeName, "subagent")
		case "swarm":
			// one tool for the whole swarm: only adding to it starts one
			if strings.EqualFold(str("action", "Action"), "add") {
				c.Type = firstOf(typeName, "subagent")
			}
		case "task", "agent":
			// Names of other things too: a sub-agent when it is given
			// the work to do.
			if c.Prompt != "" {
				c.Type = "subagent"
			}
		}
	}
	if c.Description == "" && c.Type != "" {
		c.Description = role
	}
	if c.Description == "" {
		c.Description, c.Placeholder = title, true
	}
	return c, c.Type != ""
}

// toolName is a call's title as a tool's name: "Invoke Subagent" and
// "invoke-subagent" are invoke_subagent.
func toolName(title string) string {
	return strings.NewReplacer(" ", "_", "-", "_").Replace(strings.ToLower(strings.TrimSpace(title)))
}

func firstOf(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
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

// launchedPrefixes start the answer of a call that only started its
// sub-agent: Claude Code's Agent tool with run_in_background ("Async agent
// launched successfully"), Antigravity's invoke_subagent ("Created the
// following subagent: …").
var launchedPrefixes = []string{"Async agent launched", "Created the following subagent"}

// Launched: a sub-agent call's result says only that it was sent to the
// background (it answers at once); its work is still to come.
func Launched(result string) bool {
	result = strings.TrimSpace(result)
	for _, p := range launchedPrefixes {
		if strings.HasPrefix(result, p) {
			return true
		}
	}
	return false
}
