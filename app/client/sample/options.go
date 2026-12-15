package sample

import (
	"context"
	"fmt"
	"strings"

	"paddock/app/client"
)

// mockOptions are the options a mock session's agent reports.
func mockOptions(program, effort string) []client.ConfigOption {
	levels := func(ids ...string) []client.ConfigChoice {
		var out []client.ConfigChoice
		for _, id := range ids {
			out = append(out, client.ConfigChoice{Value: id, Name: strings.ToUpper(id[:1]) + id[1:]})
		}
		return out
	}
	switch program {
	case "claude":
		return []client.ConfigOption{
			{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", Value: nonEmpty(effort, "high"), Choices: append([]client.ConfigChoice{{Value: "default", Name: "Default"}}, levels("low", "medium", "high", "xhigh", "max")...)}, // as Claude Code's own driver lists it
			{ID: "fast", Name: "Fast mode", Description: "Faster output, at a higher price", Type: "boolean"},
		}
	case "codex":
		return []client.ConfigOption{
			{ID: "reasoning_effort", Name: "Reasoning effort", Category: "thought_level", Type: "select", Value: nonEmpty(effort, "medium"), Choices: levels("low", "medium", "high", "xhigh")},
			{ID: "collaboration_mode", Name: "Collaboration mode", Category: "collaboration_mode", Type: "select", Value: "default",
				Choices: []client.ConfigChoice{{Value: "default", Name: "Default"}, {Value: "plan", Name: "Plan"}}},
			{ID: "fast-mode", Name: "Fast mode", Description: "1.5x speed, increased usage", Category: "speed", Type: "boolean"},
		}
	}
	return nil
}

func (m *Mock) SetConfig(ctx context.Context, sessionID, id string, value any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[sessionID]
	a := m.agentLocked(sessionID)
	if d == nil || a == nil {
		return fmt.Errorf("no session %s", sessionID)
	}
	if id == "model" {
		v, _ := value.(string)
		if v == "" {
			return fmt.Errorf("no model")
		}
		a.Model = v
		m.notify(client.Change{Kind: "workspace"})
		m.notify(client.Change{Kind: "session", SessionID: sessionID})
		return nil
	}
	for i := range d.Options {
		o := &d.Options[i]
		if o.ID != id {
			continue
		}
		if o.Type == "boolean" {
			on, ok := value.(bool)
			if !ok {
				return fmt.Errorf("%s: the value must be true or false", o.Name)
			}
			o.On = on
		} else {
			v, _ := value.(string)
			found := false
			for _, c := range o.Choices {
				found = found || c.Value == v
			}
			if !found {
				return fmt.Errorf("%s: the value must be one of its choices", o.Name)
			}
			o.Value = v
			if o.IsEffort() {
				a.Effort = v
			}
		}
		m.notify(client.Change{Kind: "workspace"})
		m.notify(client.Change{Kind: "session", SessionID: sessionID})
		return nil
	}
	return fmt.Errorf("the agent has no setting %q", id)
}

// mockCaps mirrors agentcfg.Supports for the sample programs.
func mockCaps(program string) client.AgentCaps {
	switch program {
	case "claude":
		return client.AgentCaps{Compact: "percent", CompactToggle: true, MaxTurns: true, Budget: true, Dirs: true, Instructions: true,
			OutputStyle: true, Tools: true, HooksOff: true, RunMode: true}
	case "codex":
		return client.AgentCaps{Compact: "tokens", Dirs: true, Instructions: true, WebSearch: true, NetworkAccess: true, ApprovalsReviewer: true}
	case "goose":
		return client.AgentCaps{Compact: "fraction", CompactToggle: true, MaxTurns: true, Unverified: true}
	case "antigravity":
		return client.AgentCaps{Compact: "tokens_or_percent", Unverified: true}
	case "copilot":
		return client.AgentCaps{Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Tools: true, Sandbox: true, MaxAICredits: true, Unverified: true}
	case "opencode":
		// No threshold of its own, and its sessions list /compact: Paddock
		// runs it between turns (agentcfg.Caps.CompactVia).
		return client.AgentCaps{Compact: "percent", CompactToggle: true, CompactVia: "compact"}
	}
	return client.AgentCaps{}
}

// mockReported is what the sample's Claude Code and Codex reported; the
// other programs have not run a session yet.
func mockReported(program string) *client.AgentReported {
	switch program {
	case "claude":
		return &client.AgentReported{
			Modes: []client.ModeOption{{ID: "default", Name: "Default"}, {ID: "acceptEdits", Name: "Accept Edits"}, {ID: "plan", Name: "Plan Mode"},
				{ID: "auto", Name: "Auto"}, {ID: "bypassPermissions", Name: "Bypass Permissions"}},
			Options:      mockOptions(program, ""),
			Capabilities: []string{"additionalDirectories", "systemPrompt"},
		}
	case "codex":
		return &client.AgentReported{
			Modes: []client.ModeOption{{ID: "read-only", Name: "Read only"}, {ID: "auto", Name: "Auto"}, {ID: "agent", Name: "Auto review"},
				{ID: "full-access", Name: "Full access"}},
			Options: mockOptions(program, ""),
		}
	}
	return nil
}
