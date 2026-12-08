package codex

import (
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
// reasoning effort; none when the app-server listed no models.
func (s *session) configOptions() []acp.ConfigOption {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.models) == 0 {
		return nil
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
	return out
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
	default:
		return fmt.Errorf("unknown config option %q", id)
	}
	return nil
}
