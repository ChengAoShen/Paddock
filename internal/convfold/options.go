package convfold

import (
	"encoding/json"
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

// WireOption is an ACP config option as agentd passes it on.
type WireOption struct {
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

// ConfigOptions converts the agent's options, flattening grouped choices.
func ConfigOptions(list []WireOption) []ConfigOption {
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
