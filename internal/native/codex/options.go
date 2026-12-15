package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"paddock/internal/acp"
)

// Launch is what session/new and session/load take in _meta.paddock: how
// the session's thread is started, besides what ACP itself carries.
type Launch struct {
	// Model is thread/start's model; Effort the reasoning effort, sent
	// with each turn/start.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// Config is thread/start's config: Codex config keys (dotted paths)
	// and their values, as -c would set them.
	Config map[string]any `json:"config,omitempty"`
	// Instructions are thread/start's developerInstructions.
	Instructions string `json:"instructions,omitempty"`
	// Args are more arguments for `codex app-server`, as they are.
	Args []string `json:"args,omitempty"`
}

// launchOf reads _meta.paddock.
func launchOf(meta json.RawMessage) Launch {
	var m struct {
		Paddock Launch `json:"paddock"`
	}
	_ = json.Unmarshal(meta, &m)
	return m.Paddock
}

// The config options' ids (the ACP adapter's).
const (
	modelOption  = "model"
	effortOption = "reasoning_effort"
	// collabOption is Codex's collaboration mode, "default" or "plan":
	// in plan Codex plans and proposes, changing nothing (turn/start's
	// collaborationMode). Paddock's plan mode sets it (agentcfg's
	// PlanOption for Codex).
	collabOption = "collaboration_mode"
	// fastOption is Codex's fast mode: the model's faster service tier
	// (model/list's serviceTiers, "priority" named Fast), at more usage;
	// turn/start's serviceTier. Its id is codex-acp's, so a setting made
	// for the adapter still applies.
	fastOption = "fast-mode"
)

// modelInfo is a model of model/list.
type modelInfo struct {
	ID            string `json:"id"`
	Model         string `json:"model"`
	Name          string `json:"displayName"`
	Hidden        bool   `json:"hidden"`
	IsDefault     bool   `json:"isDefault"`
	DefaultEffort string `json:"defaultReasoningEffort"`
	Efforts       []struct {
		Effort      string `json:"reasoningEffort"`
		Description string `json:"description"`
	} `json:"supportedReasoningEfforts"`
	// Tiers are its faster service tiers; DefaultTier the one it runs on
	// unless told otherwise ("" the standard).
	Tiers []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"serviceTiers"`
	DefaultTier string `json:"defaultServiceTier"`
}

// slug is what thread/start and turn/start take as the model.
func (m modelInfo) slug() string {
	if m.Model != "" {
		return m.Model
	}
	return m.ID
}

// listModels asks the app-server for its models; none when it cannot say
// (an older Codex, no sign-in), and the session then has no model option.
func listModels(ctx context.Context, p *appServer) []modelInfo {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var out []modelInfo
	cursor := ""
	for page := 0; page < 10; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var res struct {
			Data []modelInfo `json:"data"`
			Next *string     `json:"nextCursor"`
		}
		if err := p.call(ctx, "model/list", params, &res); err != nil {
			return out
		}
		for _, m := range res.Data {
			if !m.Hidden && m.slug() != "" {
				out = append(out, m)
			}
		}
		if res.Next == nil || *res.Next == "" {
			break
		}
		cursor = *res.Next
	}
	return out
}

// info is the listed model with slug id.
func (s *session) info(id string) (modelInfo, bool) {
	for _, m := range s.models {
		if m.slug() == id {
			return m, true
		}
	}
	return modelInfo{}, false
}

// listed is model as Codex lists it: one of Paddock's pool models
// (codex/gpt-6-luna) whose model Codex lists is that model's slug, which
// the gateway serves from the pool all the same and which keeps Codex's
// own settings for the model (its efforts). Any other model is itself.
func (s *session) listed(model string) string {
	provider, slug, ok := strings.Cut(model, "/")
	if !ok || provider == "group" {
		return model
	}
	if _, ok := s.info(slug); ok {
		return slug
	}
	return model
}

// configOptions are the model and, for a model with efforts, the
// reasoning effort (none when the app-server listed no models), and the
// collaboration mode.
func (s *session) configOptions() []acp.ConfigOption {
	s.mu.Lock()
	defer s.mu.Unlock()
	collab, _ := json.Marshal(cmp.Or(s.collabKind, "default"))
	plan := acp.ConfigOption{ID: collabOption, Name: "Collaboration mode", Type: "select", CurrentValue: collab,
		Options: []acp.ConfigValue{{Value: "default", Name: "Default"}, {Value: "plan", Name: "Plan"}}}
	if len(s.models) == 0 {
		return []acp.ConfigOption{plan}
	}
	var choices []acp.ConfigValue
	known := false
	for _, m := range s.models {
		name := m.Name
		if name == "" {
			name = m.slug()
		}
		choices = append(choices, acp.ConfigValue{Value: m.slug(), Name: name})
		known = known || m.slug() == s.model
	}
	if !known && s.model != "" {
		choices = append(choices, acp.ConfigValue{Value: s.model, Name: s.model})
	}
	cur, _ := json.Marshal(s.model)
	out := []acp.ConfigOption{{ID: modelOption, Name: "Model", Category: "model", Type: "select", CurrentValue: cur, Options: choices}}
	if m, ok := s.info(s.model); ok && len(m.Efforts) > 0 {
		effort := s.effort
		if effort == "" {
			effort = m.DefaultEffort
		}
		var levels []acp.ConfigValue
		for _, e := range m.Efforts {
			levels = append(levels, acp.ConfigValue{Value: e.Effort, Name: effortName(e.Effort)})
		}
		eff, _ := json.Marshal(effort)
		out = append(out, acp.ConfigOption{ID: effortOption, Name: "Reasoning effort", Category: "thought_level", Type: "select", CurrentValue: eff, Options: levels})
	}
	if m, ok := s.info(s.model); ok && len(m.Tiers) > 0 {
		on, _ := json.Marshal(s.fastOn(m))
		out = append(out, acp.ConfigOption{ID: fastOption, Name: "Fast mode", Description: m.Tiers[0].Description, Category: "speed", Type: "boolean", CurrentValue: on})
	}
	return append(out, plan)
}

// fastOn says whether the session runs model m on its faster tier: as
// asked, else as m runs by default. s.mu is held.
func (s *session) fastOn(m modelInfo) bool {
	if s.tierSet {
		return s.tier != ""
	}
	return m.DefaultTier != "" && m.DefaultTier == m.Tiers[0].ID
}

// serviceTier is turn/start's serviceTier once fast mode was chosen: the
// faster tier, or for standard speed "default" where the model runs
// faster by default and null (no override) where it does not. ok is
// false when nothing is to be sent. s.mu is held.
func (s *session) serviceTier() (tier any, ok bool) {
	if !s.tierSet {
		return nil, false
	}
	if s.tier != "" {
		return s.tier, true
	}
	if m, known := s.info(s.model); known && m.DefaultTier != "" {
		return "default", true
	}
	return nil, true
}

func effortName(id string) string {
	switch id {
	case "xhigh":
		return "Extra high"
	case "":
		return id
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

// setConfig changes the model or the effort for the next turns.
func (s *session) setConfig(id, value string) error {
	if value == "" {
		return fmt.Errorf("%s: no value", id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch id {
	case modelOption:
		value = s.listed(value)
		s.model, s.modelSet = value, true
		// An effort the new model does not have gives way to its default.
		if m, ok := s.info(value); ok && s.effort != "" {
			has := false
			for _, e := range m.Efforts {
				has = has || e.Effort == s.effort
			}
			if !has {
				s.effort, s.effortSet = m.DefaultEffort, m.DefaultEffort != ""
			}
		}
	case effortOption:
		if m, ok := s.info(s.model); ok && len(m.Efforts) > 0 {
			has := false
			for _, e := range m.Efforts {
				has = has || e.Effort == value
			}
			if !has {
				return fmt.Errorf("%s has no reasoning effort %q", s.model, value)
			}
		}
		s.effort, s.effortSet = value, true
	case fastOption:
		m, ok := s.info(s.model)
		if !ok || len(m.Tiers) == 0 {
			return fmt.Errorf("%s has no fast mode", s.model)
		}
		s.tier, s.tierSet = "", true
		if value == "true" {
			s.tier = m.Tiers[0].ID
		}
	case collabOption:
		if value != "default" && value != "plan" {
			return fmt.Errorf("unknown collaboration mode %q", value)
		}
		s.collabKind, s.collabDirty = value, true
	default:
		return fmt.Errorf("unknown config option %q", id)
	}
	return nil
}

// collabMode is turn/start's collaborationMode for the session's
// collaboration mode, with the model and effort it runs (the mode's
// settings take their place); nil when there is nothing to send: the
// default mode already in force, or no model known yet.
func (s *session) collabMode() map[string]any {
	if !s.collabDirty && s.collabKind != "plan" || s.model == "" {
		return nil
	}
	settings := map[string]any{"model": s.model, "developer_instructions": nil}
	if s.effort != "" {
		settings["reasoning_effort"] = s.effort
	}
	return map[string]any{"mode": cmp.Or(s.collabKind, "default"), "settings": settings}
}
