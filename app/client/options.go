package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// ConfigOption is a setting the agent itself reports for a session (an
// ACP session config option): its model, reasoning effort, fast mode,
// Codex's collaboration mode… Type is "select" (Value is one of Choices)
// or "boolean" (On).
type ConfigOption struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Category    string         `json:"category,omitempty"` // model | mode | thought_level | …
	Type        string         `json:"type"`
	Value       string         `json:"value,omitempty"`
	On          bool           `json:"on,omitempty"`
	Choices     []ConfigChoice `json:"choices,omitempty"`
}

// ConfigChoice is one value of a select option.
type ConfigChoice struct {
	Value string `json:"value"`
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
}

// ModeOption is one of the agent's own session modes.
type ModeOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ConfigOps are sources that can set a session's config options.
type ConfigOps interface {
	// SetConfig sets option id of a running session: value is a select
	// option's value id (a string) or a boolean option's bool. "model"
	// also reaches an agent with only the older model selector.
	SetConfig(ctx context.Context, sessionID, id string, value any) error
}

// IsEffort reports whether o is the agent's reasoning-effort option.
func (o ConfigOption) IsEffort() bool {
	if o.Category == "thought_level" {
		return true
	}
	id := strings.ToLower(o.ID)
	return o.Category == "" && o.Type != "boolean" && (strings.Contains(id, "effort") || strings.Contains(id, "reasoning") || strings.Contains(id, "thought"))
}

// Label is the name of the option's current choice.
func (o ConfigOption) Label() string {
	for _, c := range o.Choices {
		if c.Value == o.Value {
			return nonEmpty(c.Name, c.Value)
		}
	}
	return o.Value
}

// EffortOption is the reasoning-effort option among opts.
func EffortOption(opts []ConfigOption) (ConfigOption, bool) {
	for _, o := range opts {
		if o.Category == "thought_level" {
			return o, true
		}
	}
	for _, o := range opts {
		if o.IsEffort() {
			return o, true
		}
	}
	return ConfigOption{}, false
}

// OtherOptions are the options the composer has no pill for: not the
// model, the mode or the effort.
func OtherOptions(opts []ConfigOption) []ConfigOption {
	eff, _ := EffortOption(opts)
	var out []ConfigOption
	for _, o := range opts {
		if o.Category == "model" || o.Category == "mode" || (eff.ID != "" && o.ID == eff.ID) {
			continue
		}
		if o.Category == "" && (o.ID == "model" || o.ID == "mode") {
			continue
		}
		out = append(out, o)
	}
	return out
}

// wireOption is an ACP config option as agentd passes it on.
type wireOption struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	Category     string          `json:"category"`
	Type         string          `json:"type"`
	CurrentValue json.RawMessage `json:"currentValue"`
	Options      []wireChoice    `json:"options"`
}

type wireChoice struct {
	Value   string       `json:"value"`
	Name    string       `json:"name"`
	Group   string       `json:"group"`
	Options []wireChoice `json:"options"` // a group's choices
}

// configOptions converts the agent's options, flattening grouped choices.
func configOptions(list []wireOption) []ConfigOption {
	out := make([]ConfigOption, 0, len(list))
	for _, w := range list {
		o := ConfigOption{ID: w.ID, Name: nonEmpty(w.Name, w.ID), Description: w.Description, Category: w.Category, Type: nonEmpty(w.Type, "select")}
		if o.Type == "boolean" {
			_ = json.Unmarshal(w.CurrentValue, &o.On)
		} else {
			_ = json.Unmarshal(w.CurrentValue, &o.Value)
		}
		for _, c := range w.Options {
			if len(c.Options) == 0 {
				o.Choices = append(o.Choices, ConfigChoice{Value: c.Value, Name: nonEmpty(c.Name, c.Value)})
				continue
			}
			for _, g := range c.Options {
				o.Choices = append(o.Choices, ConfigChoice{Value: g.Value, Name: nonEmpty(g.Name, g.Value), Group: nonEmpty(c.Name, c.Group)})
			}
		}
		out = append(out, o)
	}
	return out
}

// SetConfig sets one of a session's config options.
func (a *Agentd) SetConfig(ctx context.Context, id, option string, value any) error {
	return a.do(ctx, http.MethodPost, "/v1/sessions/"+id+"/config", map[string]any{"id": option, "value": value}, nil)
}

func (l *Live) SetConfig(ctx context.Context, sessionID, id string, value any) error {
	err := l.agentd.SetConfig(ctx, sessionID, id, value)
	if err == nil {
		l.notify(Change{Kind: "workspace"})
		l.notify(Change{Kind: "session", SessionID: sessionID})
	}
	return err
}

// mockOptions are the options a mock session's agent reports.
func mockOptions(program, effort string) []ConfigOption {
	levels := func(ids ...string) []ConfigChoice {
		var out []ConfigChoice
		for _, id := range ids {
			out = append(out, ConfigChoice{Value: id, Name: strings.ToUpper(id[:1]) + id[1:]})
		}
		return out
	}
	switch program {
	case "claude":
		return []ConfigOption{
			{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", Value: nonEmpty(effort, "high"), Choices: append([]ConfigChoice{{Value: "default", Name: "Default"}}, levels("low", "medium", "high", "xhigh", "max")...)}, // as Claude Code's own driver lists it
			{ID: "fast", Name: "Fast mode", Description: "Faster output, at a higher price", Type: "boolean"},
		}
	case "codex":
		return []ConfigOption{
			{ID: "reasoning_effort", Name: "Reasoning effort", Category: "thought_level", Type: "select", Value: nonEmpty(effort, "medium"), Choices: levels("low", "medium", "high", "xhigh")},
			{ID: "collaboration_mode", Name: "Collaboration mode", Category: "collaboration_mode", Type: "select", Value: "default",
				Choices: []ConfigChoice{{Value: "default", Name: "Default"}, {Value: "plan", Name: "Plan"}}},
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
		m.notify(Change{Kind: "workspace"})
		m.notify(Change{Kind: "session", SessionID: sessionID})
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
		m.notify(Change{Kind: "workspace"})
		m.notify(Change{Kind: "session", SessionID: sessionID})
		return nil
	}
	return fmt.Errorf("the agent has no setting %q", id)
}

var (
	_ ConfigOps = (*Live)(nil)
	_ ConfigOps = (*Mock)(nil)
)

// mockCaps mirrors agentcfg.Supports for the sample programs.
func mockCaps(program, driver string) AgentCaps {
	switch program {
	case "claude":
		return AgentCaps{Compact: "percent", CompactToggle: true, MaxTurns: true, Budget: true, Dirs: true, Instructions: true,
			OutputStyle: true, Tools: true, HooksOff: true}
	case "codex":
		return AgentCaps{Compact: "tokens", Dirs: true, Instructions: true, WebSearch: true, NetworkAccess: true, ApprovalsReviewer: true}
	case "goose":
		return AgentCaps{Compact: "fraction", CompactToggle: true, MaxTurns: true, Unverified: true}
	case "antigravity":
		return AgentCaps{Compact: "tokens_or_percent", Unverified: true}
	case "copilot":
		return AgentCaps{Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Tools: true, Sandbox: true, MaxAICredits: true, Unverified: true}
	case "opencode":
		// No threshold of its own, and its sessions list /compact: Paddock
		// runs it between turns (agentcfg.Caps.CompactVia).
		return AgentCaps{Compact: "percent", CompactToggle: true, CompactVia: "compact"}
	}
	return AgentCaps{}
}

// mockReported is what the sample's Claude Code and Codex reported; the
// other programs have not run a session yet.
func mockReported(program string) *AgentReported {
	switch program {
	case "claude":
		return &AgentReported{
			Modes: []ModeOption{{ID: "default", Name: "Default"}, {ID: "acceptEdits", Name: "Accept Edits"}, {ID: "plan", Name: "Plan Mode"},
				{ID: "auto", Name: "Auto"}, {ID: "bypassPermissions", Name: "Bypass Permissions"}},
			Options:      mockOptions(program, ""),
			Capabilities: []string{"additionalDirectories", "systemPrompt"},
		}
	case "codex":
		return &AgentReported{
			Modes: []ModeOption{{ID: "read-only", Name: "Read-only"}, {ID: "workspace-write", Name: "Workspace access"}, {ID: "agent", Name: "Auto review"},
				{ID: "agent-full-access", Name: "Full access"}},
			Options: mockOptions(program, ""),
		}
	}
	return nil
}

// unsetLevel reports whether an effort choice stands for "nothing chosen"
// (Claude Code's "default": no --effort given), not for a level.
func unsetLevel(c ConfigChoice) bool {
	v := strings.ToLower(strings.TrimSpace(c.Value))
	return v == "" || v == "default" || v == "auto"
}

// EffortLevels are the real levels of an effort option: the placeholder
// for "nothing chosen" is not among them.
func EffortLevels(o ConfigOption) []ConfigChoice {
	var out []ConfigChoice
	for _, c := range o.Choices {
		if !unsetLevel(c) {
			out = append(out, c)
		}
	}
	return out
}

// EffortInForce is the effort level the session is running at: the one
// the agent reports as current; when that is "nothing chosen", the level
// the session was started with, then the level Paddock's defaults for the
// agent set. ok is false when none of them names one of the agent's
// levels (Claude Code then uses its own, which it does not tell).
func EffortInForce(o ConfigOption, started, agentDefault string) (ConfigChoice, bool) {
	levels := EffortLevels(o)
	for _, v := range []string{o.Value, started, agentDefault} {
		for _, c := range levels {
			if v != "" && c.Value == v {
				return c, true
			}
		}
	}
	return ConfigChoice{}, false
}
