package team

import (
	"sort"
	"time"

	"paddock/internal/store"
)

// Machine is a computer a team's agents run on, as the board shows it
// (CONCEPTS.md §3 "多机器的可视化"): the Hub itself ("local") or a node.
type Machine struct {
	Name     string `json:"name"` // "local" for the Hub, else the node's name
	Kind     string `json:"kind"` // hub | ssh | dial-in
	Hostname string `json:"hostname,omitempty"`
	OS       string `json:"os,omitempty"`
	Arch     string `json:"arch,omitempty"`
	This     bool   `json:"this,omitempty"` // the Hub
	// Online is the connection to the Hub; Status is online | connecting
	// | offline (with Error).
	Online   bool      `json:"online"`
	Status   string    `json:"status"`
	Error    string    `json:"error,omitempty"`
	LastSeen time.Time `json:"last_seen,omitzero"`
	// LatencyMS is the round trip to the node over its connection (0 for
	// the Hub or unknown).
	LatencyMS float64 `json:"latency_ms,omitempty"`
	CPUs      int     `json:"cpus,omitempty"`
	Load      float64 `json:"load"`               // 1-minute load average
	MemUsed   float64 `json:"mem_used,omitempty"` // 0..1 (0: unknown)
	MemTotal  uint64  `json:"mem_total,omitempty"`
	// Sessions are the live sessions on the machine (every team);
	// Agents are this team's agents on it (in TeamStatus).
	Sessions int `json:"sessions"`
	Agents   int `json:"agents"`
}

// SetMachines gives the Hub the machines it can run agents on (the nodes
// layer's view, internal/nodes); without it the board knows only the
// devices its members name and whether their sessions are reachable.
func (h *Hub) SetMachines(f func() []Machine) {
	h.mu.Lock()
	h.machinesFn = f
	h.mu.Unlock()
}

// machines are the Hub and the machines a team's members run on, with
// how many of them each runs.
func (h *Hub) machines(members []MemberState) []Machine {
	h.mu.Lock()
	f := h.machinesFn
	h.mu.Unlock()
	known := map[string]Machine{}
	if f != nil {
		for _, m := range f() {
			known[normDevice(m.Name)] = m
		}
	}
	count := map[string]int{"local": 0}
	offline := map[string]bool{}
	for _, m := range members {
		if m.Status == "handed_off" {
			continue
		}
		count[m.Machine]++
		offline[m.Machine] = offline[m.Machine] || m.Offline
	}
	out := make([]Machine, 0, len(count))
	for name, n := range count {
		m, ok := known[name]
		if !ok {
			m = Machine{Name: name, Kind: "ssh", Online: !offline[name], Status: "online"}
			if name == "local" {
				m.Kind, m.This = "hub", true
			} else if offline[name] {
				m.Status = "offline"
			}
		}
		m.Name, m.Agents = name, n
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].This != out[j].This {
			return out[i].This
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// MessageView is a bus message as an edge on the board: the machines its
// ends run on and whether it crossed the network.
type MessageView struct {
	store.BusMessage
	// FromDevice and ToDevice are machine names ("local" is the Hub);
	// empty for the person and for messages to everyone.
	FromDevice string `json:"from_device,omitempty"`
	ToDevice   string `json:"to_device,omitempty"`
	// CrossMachine: the message went between two machines (for "*": the
	// sender's machine and at least one teammate's differ).
	CrossMachine bool `json:"cross_machine"`
}

func (h *Hub) messageViews(msgs []store.BusMessage) []MessageView {
	devs := map[string]string{}
	dev := func(id string) string {
		if id == store.ToHuman || id == store.ToAll || id == "" {
			return ""
		}
		if d, ok := devs[id]; ok {
			return d
		}
		d := ""
		if x, err := h.db.Session(id); err == nil {
			d = device(x)
		}
		devs[id] = d
		return d
	}
	out := make([]MessageView, 0, len(msgs))
	for _, m := range msgs {
		v := MessageView{BusMessage: m, FromDevice: dev(m.From), ToDevice: dev(m.To)}
		switch {
		case m.To == store.ToAll && v.FromDevice != "":
			if ms, err := h.members(m.Team); err == nil {
				for _, x := range ms {
					if x.ID != m.From && device(x) != v.FromDevice {
						v.CrossMachine = true
					}
				}
			}
		case v.FromDevice != "" && v.ToDevice != "":
			v.CrossMachine = v.FromDevice != v.ToDevice
		}
		out = append(out, v)
	}
	return out
}
