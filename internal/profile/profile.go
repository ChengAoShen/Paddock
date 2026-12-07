// Package profile keeps named sets of agent wirings ("work": Codex on
// group/coding, Claude Code on its subscription…) in profiles.json under
// Paddock's config folder, and switches every agent to one in one go.
package profile

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
)

// Wiring is one agent's place in a profile.
type Wiring struct {
	Model   string `json:"model"`
	Gateway bool   `json:"gateway,omitempty"` // Claude Code through the gateway
}

// Profile is a named set of wirings, by agent id.
type Profile struct {
	Agents map[string]Wiring `json:"agents"`
}

// File is profiles.json.
type File struct {
	Active   string             `json:"active,omitempty"`
	Profiles map[string]Profile `json:"profiles"`
}

// Path is profiles.json in Paddock's folder.
func Path(e agentcfg.Env) string { return filepath.Join(e.Paddock, "profiles.json") }

// Load reads the profiles; a missing file is none.
func Load(e agentcfg.Env) (*File, error) {
	f := &File{Profiles: map[string]Profile{}}
	b, err := edit.Read(Path(e))
	if err != nil || b == nil {
		return f, err
	}
	if err := json.Unmarshal(b, f); err != nil {
		return nil, err
	}
	if f.Profiles == nil {
		f.Profiles = map[string]Profile{}
	}
	return f, nil
}

// Save writes the profiles.
func (f *File) Save(e agentcfg.Env) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return edit.WriteAtomic(Path(e), append(b, '\n'))
}

// Names lists the profiles, sorted.
func (f *File) Names() []string {
	var out []string
	for n := range f.Profiles {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Snapshot is the profile of every agent Paddock has wired now.
func Snapshot(e agentcfg.Env) (Profile, error) {
	p := Profile{Agents: map[string]Wiring{}}
	for _, a := range agentcfg.Agents {
		m, err := agentcfg.LoadManifest(e, a.ID)
		if err != nil {
			return p, err
		}
		if m != nil {
			p.Agents[a.ID] = Wiring{Model: m.Model, Gateway: m.Gateway}
		}
	}
	return p, nil
}

// Step is what applying a profile did to one agent.
type Step struct {
	Agent   string
	Action  string // "use" | "restore"
	Changes []agentcfg.Change
	Err     error
}

// Apply wires every agent of p, and puts back the agents Paddock wired
// that p leaves out, so the machine ends up exactly on p. base and key are
// the gateway's. An agent that fails doesn't stop the others.
func Apply(e agentcfg.Env, p Profile, base, key string, dry bool) []Step {
	var steps []Step
	ids := make([]string, 0, len(p.Agents))
	for id := range p.Agents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		w := p.Agents[id]
		s := Step{Agent: id, Action: "use"}
		if a := agentcfg.Find(id); a == nil {
			s.Err = fmt.Errorf("unknown agent %q", id)
		} else {
			s.Changes, s.Err = agentcfg.Use(e, a, agentcfg.Target{Model: w.Model, Gateway: w.Gateway, Base: base, Key: key}, dry)
		}
		steps = append(steps, s)
	}
	for _, a := range agentcfg.Agents {
		if _, in := p.Agents[a.ID]; in {
			continue
		}
		if m, _ := agentcfg.LoadManifest(e, a.ID); m == nil {
			continue
		}
		s := Step{Agent: a.ID, Action: "restore"}
		s.Changes, s.Err = agentcfg.Restore(e, a, false, dry)
		steps = append(steps, s)
	}
	return steps
}
