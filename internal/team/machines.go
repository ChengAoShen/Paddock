package team

import (
	"sort"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// Machine is a computer a team's agents run on, as the board shows it
// (agentd.Machine, so internal/nodes can list them without the team layer).
type Machine = agentd.Machine

// SetMachines gives the Hub the machines it can run agents on (the nodes
// layer's view, internal/nodes); without it the board knows only the
// devices its members name and whether their sessions are reachable.
func (h *Hub) SetMachines(f func() []Machine) {
	h.mu.Lock()
	h.machinesFn = f
	h.mu.Unlock()
}

// MachinesFunc is what SetMachines gave (nil before it).
func (h *Hub) MachinesFunc() func() []Machine {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.machinesFn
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
			known[NormDevice(m.Name)] = m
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
			d = DeviceOf(x)
		}
		devs[id] = d
		return d
	}
	out := make([]MessageView, 0, len(msgs))
	for _, m := range msgs {
		v := MessageView{BusMessage: m, FromDevice: dev(m.From), ToDevice: dev(m.To)}
		switch {
		case m.To == store.ToAll && v.FromDevice != "":
			if ms, err := h.Members(m.Team); err == nil {
				for _, x := range ms {
					if x.ID != m.From && DeviceOf(x) != v.FromDevice {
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
