package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paddock/internal/acp"
)

// ---- modes and models ----

func (s *session) modes() []acp.SessionMode {
	m := []acp.SessionMode{
		{ID: modeDefault, Name: "Default", Description: "Ask before edits and commands"},
		{ID: modeEdits, Name: "Accept Edits", Description: "Edit files without asking"},
		{ID: modePlan, Name: "Plan Mode", Description: "Plan without changing anything"},
		{ID: modeAuto, Name: "Auto", Description: "Claude Code decides what is safe to run without asking"},
	}
	if canBypass() {
		m = append(m, acp.SessionMode{ID: modeBypass, Name: "Bypass Permissions", Description: "Never ask"})
	}
	return m
}

func (s *session) knownMode(id string) bool {
	for _, m := range s.modes() {
		if m.ID == id {
			return true
		}
	}
	return false
}

func (s *session) modeState() *acp.SessionModeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &acp.SessionModeState{CurrentModeID: s.mode, AvailableModes: s.modes()}
}

// setMode switches Claude's permission mode.
func (s *session) setMode(ctx context.Context, id string) error {
	if !s.knownMode(id) {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: "unknown mode " + id}
	}
	if _, err := s.running(ctx); err != nil {
		return err
	}
	resp, err := s.control(ctx, map[string]any{"subtype": "set_permission_mode", "mode": id})
	if err != nil {
		return err
	}
	var r struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(resp, &r)
	if r.Mode == "" {
		r.Mode = id
	}
	s.modeChanged(r.Mode)
	return nil
}

// modeChanged records Claude's mode and tells the client when it moved.
func (s *session) modeChanged(id string) {
	if !s.knownMode(id) {
		return
	}
	s.mu.Lock()
	same := s.mode == id
	if id == modePlan && s.mode != modePlan {
		s.prePlan = s.mode
	}
	s.mode = id
	s.mu.Unlock()
	if !same {
		s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateCurrentMode, "currentModeId": id})
	}
}

// noteCommandInfo keeps the descriptions of the commands in Claude Code's
// initialize reply ({"commands": [{name, description}]}).
func (s *session) noteCommandInfo(resp json.RawMessage) {
	var r struct {
		Commands []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"commands"`
		Models []claudeModel `json:"models"`
	}
	if json.Unmarshal(resp, &r) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(r.Models) > 0 {
		s.catalog = r.Models
	}
	for _, c := range r.Commands {
		if c.Description != "" {
			if s.cmdInfo == nil {
				s.cmdInfo = map[string]string{}
			}
			s.cmdInfo[strings.TrimPrefix(c.Name, "/")] = c.Description
		}
	}
}

// commandsChanged announces the slash commands and skills the init message
// lists as available_commands_update, which fills the "/" menu; the
// description is there when Claude Code gave one.
func (s *session) commandsChanged(names []string) {
	var list []string
	seen := map[string]bool{}
	for _, n := range names {
		if n = strings.TrimPrefix(n, "/"); n != "" && !seen[n] {
			seen[n] = true
			list = append(list, n)
		}
	}
	s.mu.Lock()
	if len(list) == 0 || slices.Equal(list, s.commands) {
		s.mu.Unlock()
		return
	}
	s.commands = list
	cmds := make([]acp.AvailableCommand, len(list))
	for i, n := range list {
		cmds[i] = acp.AvailableCommand{Name: n, Description: s.cmdInfo[n]}
	}
	s.mu.Unlock()
	s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateCommands, "availableCommands": cmds})
}

// models are Claude Code's model aliases.
var models = []acp.ConfigValue{
	{Value: "default", Name: "Default (recommended)"},
	{Value: "opus", Name: "Opus"},
	{Value: "sonnet", Name: "Sonnet"},
	{Value: "haiku", Name: "Haiku"},
}

// efforts are --effort's levels; "default" passes none.
var efforts = []acp.ConfigValue{
	{Value: "default", Name: "Default"},
	{Value: "low", Name: "Low"},
	{Value: "medium", Name: "Medium"},
	{Value: "high", Name: "High"},
	{Value: "xhigh", Name: "Extra high"},
	{Value: "max", Name: "Max"},
}

func validEffort(v string) bool {
	for _, e := range efforts {
		if e.Value == v && v != "default" {
			return true
		}
	}
	return false
}

// claudeModel is a model of initialize's reply: the models Claude Code
// offers this account, and the efforts each takes.
type claudeModel struct {
	Value          string   `json:"value"`
	Resolved       string   `json:"resolvedModel"`
	Name           string   `json:"displayName"`
	SupportsEffort bool     `json:"supportsEffort"`
	Efforts        []string `json:"supportedEffortLevels"`
}

// label is the model's name with its generation: Claude Code names its
// aliases by the family alone since 2.1.35x ("Opus"), and the model each
// stands for says the rest (claude-opus-5-6: "Opus 5.6").
func (m claudeModel) label() string {
	name := m.Name
	if name == "" {
		name = m.Value
	}
	if m.Value == "default" || strings.ContainsAny(name, "0123456789") {
		return name
	}
	id, hint, _ := strings.Cut(m.Resolved, "[")
	full := idName(id)
	if !strings.HasPrefix(full, name+" ") {
		return name
	}
	if strings.EqualFold(hint, "1m]") {
		full += " (1M context)"
	}
	return full
}

// The model and effort options: the models Claude Code listed (the
// aliases when it listed none), and the efforts of the current model;
// no effort option for a model Claude Code says takes none.
func (s *session) configOptions() []acp.ConfigOption {
	s.mu.Lock()
	model, effort, catalog := s.model, s.effort, s.catalog
	s.mu.Unlock()
	if effort == "" {
		effort = "default"
	}
	cur, _ := json.Marshal(model)
	eff, _ := json.Marshal(effort)
	list, levels := slices.Clone(models), efforts
	if len(catalog) > 0 {
		list = nil
		for _, m := range catalog {
			name := m.label()
			list = append(list, acp.ConfigValue{Value: m.Value, Name: name})
		}
		for _, m := range catalog {
			if m.Value != model && (m.Resolved != model || model == "") {
				continue
			}
			levels = nil
			if m.SupportsEffort {
				levels = []acp.ConfigValue{efforts[0]}
				for _, e := range efforts[1:] {
					if slices.Contains(m.Efforts, e.Value) {
						levels = append(levels, e)
					}
				}
			}
			break
		}
	}
	// A model given by its full name is a choice too, so it shows.
	known := false
	for _, m := range list {
		known = known || m.Value == model
	}
	if !known {
		list = append(append([]acp.ConfigValue(nil), list...), acp.ConfigValue{Value: model, Name: model})
	}
	// "Default" names the model it runs on: Claude Code's own settings
	// (a /model once chosen there) may make it the dearest one.
	if real := s.defaultModel(); real != "" {
		for i := range list {
			if list[i].Value == "default" {
				list[i].Name += " · " + modelName(catalog, real)
			}
		}
	}
	out := []acp.ConfigOption{{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: cur, Options: list}}
	if len(levels) > 1 {
		out = append(out, acp.ConfigOption{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", CurrentValue: eff, Options: levels})
	}
	return out
}

// setEffort changes the effort: a running claude takes it at once (the
// effortLevel of its flag settings, apply_flag_settings), and every later
// start takes it as --effort. A model without efforts leaves it unused.
func (s *session) setEffort(ctx context.Context, v string) error {
	if v != "default" && !validEffort(v) {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("unknown effort %q", v)}
	}
	var level any = v
	if v == "default" {
		v, level = "", nil // the flag layer's effort cleared: Claude Code's own
	}
	s.mu.Lock()
	p := s.p
	s.mu.Unlock()
	alive := p != nil
	if alive {
		select {
		case <-p.exited:
			alive = false
		default:
		}
	}
	if alive {
		if _, err := s.control(ctx, map[string]any{"subtype": "apply_flag_settings", "settings": map[string]any{"effortLevel": level}}); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.effort = v
	s.mu.Unlock()
	return nil
}

// setModel switches the model (an alias or a full model id).
func (s *session) setModel(ctx context.Context, model string) error {
	if model == "" {
		return &acp.RPCError{Code: acp.CodeInvalidParams, Message: "model is required"}
	}
	if _, err := s.running(ctx); err != nil {
		return err
	}
	if _, err := s.control(ctx, map[string]any{"subtype": "set_model", "model": model}); err != nil {
		return err
	}
	s.mu.Lock()
	s.model = model
	s.mu.Unlock()
	return nil
}

// defaultModel is the model the "default" option runs on: the one Claude
// Code reported using when the session is on it, else what its settings
// name (settingsModel), else the catalog's default; "" not known.
func (s *session) defaultModel() string {
	s.mu.Lock()
	model, id, catalog := s.model, s.modelID, s.catalog
	s.mu.Unlock()
	if model == "default" && id != "" {
		return id
	}
	if m := settingsModel(s.env(), s.cwd); m != "" {
		return m
	}
	for _, m := range catalog {
		if m.Value == "default" {
			return m.Resolved
		}
	}
	return ""
}

// settingsModel is the model Claude Code takes when given no --model:
// ANTHROPIC_MODEL, else the "model" of the project's local settings, the
// project's, then the user's (its config folder's settings.json).
func settingsModel(env []string, cwd string) string {
	model := ""
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "ANTHROPIC_MODEL="); ok {
			model = strings.TrimSpace(v)
		}
	}
	if model != "" {
		return model
	}
	dir := account(env)
	if dir == "" {
		if h, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(h, ".claude")
		}
	}
	var files []string
	if cwd != "" {
		files = append(files, filepath.Join(cwd, ".claude", "settings.local.json"), filepath.Join(cwd, ".claude", "settings.json"))
	}
	if dir != "" {
		files = append(files, filepath.Join(dir, "settings.json"))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var v struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(b, &v) == nil && strings.TrimSpace(v.Model) != "" && v.Model != "default" {
			return strings.TrimSpace(v.Model)
		}
	}
	return ""
}

// modelName is a model id or alias by the name the catalog gives it, else
// as it is.
func modelName(catalog []claudeModel, id string) string {
	for _, m := range catalog {
		if m.Value != "default" && m.Name != "" && (m.Value == id || m.Resolved == id) {
			return m.label()
		}
	}
	return idName(id)
}

// idName is a model id or alias as people write it.
func idName(id string) string {
	// claude-mythos-5-2 -> Mythos 5.2; an alias (opus) -> Opus.
	parts := strings.Split(strings.TrimPrefix(id, "claude-"), "-")
	if len(parts) == 0 || parts[0] == "" || strings.Contains(id, "[") {
		return id
	}
	name := strings.ToUpper(parts[0][:1]) + parts[0][1:]
	var ver []string
	for _, p := range parts[1:] {
		if len(p) > 2 { // a date
			break
		}
		ver = append(ver, p)
	}
	if len(ver) > 0 {
		name += " " + strings.Join(ver, ".")
	}
	return name
}

// modelSeen announces the options again when the model Claude Code runs
// on changes the "default" option's name.
func (s *session) modelSeen(before string) {
	if s.defaultModel() == before {
		return
	}
	s.a.update(s.id, map[string]any{"sessionUpdate": acp.UpdateConfigOption, "configOptions": s.configOptions()})
}
