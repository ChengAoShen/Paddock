package sample

import (
	"context"

	"paddock/app/client"
)

func (m *Mock) SetDefault(ctx context.Context, agent string, d client.AgentDefault) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.ws.Defaults == nil {
		m.st.ws.Defaults = map[string]client.AgentDefault{}
	}
	m.st.ws.Defaults[agent] = d
	for i := range m.st.ws.Programs {
		p := &m.st.ws.Programs[i]
		if p.ID == agent {
			p.Tunable = mockCaps(agent)
			p.Model = d.Model
			p.Wiring = "gateway"
			if d.Direct {
				p.Wiring = "direct"
			}
		}
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}
