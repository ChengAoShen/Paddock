package agentcfg

import (
	"encoding/json"
	"path/filepath"
	"sort"

	"paddock/internal/agentcfg/edit"
)

// Default is how Paddock starts an agent when a task doesn't say otherwise:
// Claude Code on opus, Codex on gpt-6.2-sol at high effort, and so on.
// New sessions, team members and delegated workers all start from it; the
// new-task screen shows it pre-filled. Its Settings (where auto-compaction
// starts, limits, more directories, instructions, the agent's own options,
// extra environment and arguments) are the agent's working settings.
type Default struct {
	Model  string `json:"model,omitempty"`  // a model id, provider/model or group/NAME
	Mode   string `json:"mode,omitempty"`   // the agent's permission or session mode
	Effort string `json:"effort,omitempty"` // reasoning effort, when the agent has one
	Direct bool   `json:"direct,omitempty"` // the agent on its own sign-in, not the gateway (a config-file wiring must be restored for it)
	// Switch, with Direct: the agent stays on its own vendor's
	// subscription, but when one signed-in account runs out the next takes
	// over (its requests go through the gateway, limited to that vendor's
	// accounts). Claude Code and Codex.
	Switch bool   `json:"switch,omitempty"`
	Device string `json:"device,omitempty"` // node to run on; empty is the Hub
	// Driver is how Paddock talks to the agent: "" the ACP adapter, or
	// "native" its own protocol (Claude Code's stream-json, Codex's
	// app-server) through Paddock's built-in driver.
	Driver string `json:"driver,omitempty"`
	Settings
}

// IsZero reports whether d sets nothing.
func (d Default) IsZero() bool {
	return d.Model == "" && d.Mode == "" && d.Effort == "" && !d.Direct && !d.Switch && d.Device == "" && d.Driver == "" && d.Settings.IsZero()
}

// Defaults are the per-agent defaults, by agent id, in defaults.json.
type Defaults map[string]Default

// DefaultsPath is defaults.json in Paddock's folder.
func DefaultsPath(e Env) string { return filepath.Join(e.Paddock, "defaults.json") }

// LoadDefaults reads the defaults; a missing file is none.
func LoadDefaults(e Env) (Defaults, error) {
	d := Defaults{}
	b, err := edit.Read(DefaultsPath(e))
	if err != nil || b == nil {
		return d, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return d, nil
}

// Save writes the defaults, dropping empty entries.
func (d Defaults) Save(e Env) error {
	for id, v := range d {
		if v.IsZero() {
			delete(d, id)
		}
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(DefaultsPath(e), append(b, '\n'))
}

// IDs lists the agents that have defaults, sorted.
func (d Defaults) IDs() []string {
	ids := make([]string, 0, len(d))
	for id := range d {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// Fill completes a session request with the agent's defaults: fields the
// caller set win, empty ones take the default.
func (d Defaults) Fill(agent string, model, mode, effort string) (string, string, string) {
	v := d[agent]
	if model == "" {
		model = v.Model
	}
	if mode == "" {
		mode = v.Mode
	}
	if effort == "" {
		effort = v.Effort
	}
	return model, mode, effort
}
