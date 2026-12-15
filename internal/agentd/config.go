package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentcfg/edit"
)

// ConfigSetRequest sets one of a session's config options (POST
// /v1/sessions/{id}/config): the settings the agent itself reports, such
// as its model, reasoning effort or fast mode.
type ConfigSetRequest struct {
	// ID is the option's id, as the ready event's configOptions name it.
	// "model" also reaches an agent that has only the older model selector.
	ID string `json:"id"`
	// Value is a select option's value id, or a boolean option's bool.
	Value any `json:"value"`
}

// ConfigEvent is the data of a config event: the session's options as
// they are after a change Paddock made.
type ConfigEvent struct {
	ConfigOptions []acp.ConfigOption `json:"configOptions"`
	// Model and Effort are the session's, when the change was theirs.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// effortOption is the agent's reasoning-effort option: category
// thought_level, or an id naming effort.
func effortOption(opts []acp.ConfigOption) (acp.ConfigOption, bool) {
	for _, o := range opts {
		if o.Category == "thought_level" {
			return o, true
		}
	}
	for _, o := range opts {
		id := strings.ToLower(o.ID)
		if o.Type != "boolean" && (strings.Contains(id, "effort") || strings.Contains(id, "reasoning") || strings.Contains(id, "thought")) {
			return o, true
		}
	}
	return acp.ConfigOption{}, false
}

// SetConfig sets a config option of a running session and returns the
// session as it is after.
func (m *Manager) SetConfig(ctx context.Context, id string, req ConfigSetRequest) (Meta, error) {
	if m.remote(id) != nil {
		api, local, err := m.nodeAPI(id)
		if err != nil {
			return Meta{}, err
		}
		var meta Meta
		if err := api.Do(ctx, "POST", "/v1/sessions/"+local+"/config", req, &meta); err != nil {
			return meta, err
		}
		return remoteMeta(id, meta, m), nil
	}
	if strings.TrimSpace(req.ID) == "" {
		return Meta{}, errors.New("no config option id")
	}
	s, err := m.mustLive(id)
	if err != nil {
		return Meta{}, err
	}
	return s.setConfig(ctx, req.ID, req.Value)
}

// setConfig sets one option through the agent and tells clients the
// options as the agent then has them.
func (s *Session) setConfig(ctx context.Context, id string, value any) (Meta, error) {
	s.mu.Lock()
	c, sid, ready := s.client, s.meta.ACPSession, s.ready
	s.mu.Unlock()
	if c == nil || !ready || sid == "" {
		return Meta{}, errors.New("the agent is still starting")
	}
	opts := c.ConfigOptions(sid)
	var opt *acp.ConfigOption
	for i := range opts {
		if opts[i].ID == id {
			opt = &opts[i]
		}
	}
	if opt == nil && id == "model" || opt != nil && opt.Category == "model" {
		if v, _ := value.(string); v != "" {
			if meta, handled, err := s.routeByModel(v); handled {
				return meta, err
			}
		}
	}
	ev := ConfigEvent{}
	switch {
	case opt == nil && id == "model":
		// The older model selector (session/set_model).
		v, _ := value.(string)
		if err := c.SetModel(ctx, sid, v); err != nil {
			return Meta{}, err
		}
		_, ev.Model = c.Models(sid)
	case opt == nil:
		return Meta{}, fmt.Errorf("the agent has no setting %q", id)
	case opt.Type == "boolean":
		on, err := boolValue(value)
		if err != nil {
			return Meta{}, fmt.Errorf("%s: %w", opt.Name, err)
		}
		if err := c.SetConfigOption(ctx, sid, id, on); err != nil {
			return Meta{}, err
		}
	default:
		v, ok := value.(string)
		if !ok || v == "" {
			return Meta{}, fmt.Errorf("%s: the value must be one of its choices", opt.Name)
		}
		set := v
		if opt.Category == "model" {
			var err error
			if set, err = s.modelRow(c, sid, v); err != nil {
				return Meta{}, err
			}
		}
		if err := c.SetConfigOption(ctx, sid, id, set); err != nil {
			return Meta{}, err
		}
		if opt.Category == "model" {
			ev.Model = v
		} else if eo, ok := effortOption(opts); ok && eo.ID == id {
			ev.Effort = v
		}
	}
	ev.ConfigOptions = c.ConfigOptions(sid)
	if ev.ConfigOptions == nil {
		ev.ConfigOptions = []acp.ConfigOption{}
	}
	s.mu.Lock()
	if ev.Model != "" {
		s.meta.Model = ev.Model
	}
	if ev.Effort != "" {
		s.meta.Effort = ev.Effort
	}
	s.mu.Unlock()
	s.publish(EventConfig, ev)
	s.save()
	return s.Meta(), nil
}

// boolValue reads a boolean option's value: a bool, or its name.
func boolValue(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case string:
		if b, err := strconv.ParseBool(x); err == nil {
			return b, nil
		}
		switch strings.ToLower(x) {
		case "on":
			return true, nil
		case "off":
			return false, nil
		}
	}
	return false, errors.New("the value must be true or false")
}

// ---- what each agent last reported ----

// Reported is what an agent said it offers when a session of it last
// became ready: the lists the defaults editor is built from.
type Reported struct {
	Modes         []acp.SessionMode  `json:"modes,omitempty"`
	Models        []acp.ConfigValue  `json:"models,omitempty"`
	ConfigOptions []acp.ConfigOption `json:"configOptions,omitempty"`
	// Capabilities are the session capabilities it advertised
	// (additionalDirectories, systemPrompt…): what of the working settings
	// it takes through session/new.
	Capabilities []string `json:"capabilities,omitempty"`
	// Compact is the name of the command its sessions listed that
	// compacts the context (compact, compress, summarize), kept for the
	// defaults editor: Paddock-side auto-compact is offered by it.
	Compact string    `json:"compact,omitempty"`
	Time    time.Time `json:"time"`
}

var reportedMu sync.Mutex

// reportedPath is reported.json in Paddock's folder, beside defaults.json:
// by agent id, and "<id>:native" for Paddock's driver of it (the only way
// Claude Code and Codex run since 0.0.22: what their ACP adapters
// reported before, under "<id>", is no longer read).
func (m *Manager) reportedPath() string { return filepath.Join(m.opts.Home, "reported.json") }

func reportedKey(agent, driver string) string {
	if driver == "native" {
		return agent + ":native"
	}
	return agent
}

func (m *Manager) loadReported() map[string]Reported {
	out := map[string]Reported{}
	if b, err := os.ReadFile(m.reportedPath()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// Reported is what the agent last reported through driver ("" the ACP
// adapter, "native"); ok is false until a session of it has run.
func (m *Manager) Reported(agent, driver string) (Reported, bool) {
	reportedMu.Lock()
	defer reportedMu.Unlock()
	r, ok := m.loadReported()[reportedKey(agent, driver)]
	return r, ok
}

// noteReported keeps what a session's agent offers, when it changed.
func (m *Manager) noteReported(meta Meta, r Reported) {
	if len(r.Modes) == 0 && len(r.Models) == 0 && len(r.ConfigOptions) == 0 {
		return
	}
	// The current values are a session's, not the agent's: only the
	// choices are kept.
	r.ConfigOptions = append([]acp.ConfigOption(nil), r.ConfigOptions...)
	for i := range r.ConfigOptions {
		r.ConfigOptions[i].CurrentValue = nil
	}
	reportedMu.Lock()
	defer reportedMu.Unlock()
	all := m.loadReported()
	key := reportedKey(meta.Agent, meta.Driver)
	old := all[key]
	a, _ := json.Marshal(Reported{Modes: old.Modes, Models: old.Models, ConfigOptions: old.ConfigOptions, Capabilities: old.Capabilities})
	b, _ := json.Marshal(Reported{Modes: r.Modes, Models: r.Models, ConfigOptions: r.ConfigOptions, Capabilities: r.Capabilities})
	if string(a) == string(b) {
		return
	}
	r.Time = time.Now().UTC()
	r.Compact = old.Compact
	all[key] = r
	m.writeReported(all)
}

// noteCompact keeps the compact command a session's agent listed (""
// leaves what is kept: a session that lists no commands yet says nothing).
func (m *Manager) noteCompact(meta Meta, name string) {
	if name == "" {
		return
	}
	reportedMu.Lock()
	defer reportedMu.Unlock()
	all := m.loadReported()
	key := reportedKey(meta.Agent, meta.Driver)
	r := all[key]
	if r.Compact == name {
		return
	}
	r.Compact = name
	if r.Time.IsZero() {
		r.Time = time.Now().UTC()
	}
	all[key] = r
	m.writeReported(all)
}

func (m *Manager) writeReported(all map[string]Reported) {
	out, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return
	}
	if err := edit.WriteAtomic(m.reportedPath(), append(out, '\n')); err != nil {
		m.log.Warn("reported.json not written", "err", err)
	}
}
