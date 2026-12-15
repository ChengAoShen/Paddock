package sample

import (
	"context"
	"fmt"
	"strings"

	"paddock/app/client"
)

func (m *Mock) EditDeliverable(ctx context.Context, id string, e client.DeliverableEdit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.st.ws.Deliverables {
		d := &m.st.ws.Deliverables[i]
		if d.ID != id {
			continue
		}
		if e.Title != nil {
			orig := nonEmpty(d.AgentTitle, d.Title)
			d.Title, d.AgentTitle = nonEmpty(strings.TrimSpace(*e.Title), orig), ""
			if d.Title != orig {
				d.AgentTitle = orig
			}
		}
		if e.Hidden != nil {
			d.Hidden = *e.Hidden
		}
		m.notify(client.Change{Kind: "workspace"})
		return nil
	}
	return fmt.Errorf("no deliverable %s", id)
}
