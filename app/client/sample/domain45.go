package sample

import (
	"context"
	"fmt"
	"slices"
	"time"

	"paddock/app/client"
)

func (m *Mock) PreviewRestore(ctx context.Context, sessionID string, checkpoint int) (*client.RewindPreview, error) {
	return &client.RewindPreview{
		Checkpoint:   checkpoint,
		Summary:      fmt.Sprintf("Restore checkpoint #%d", checkpoint),
		Files:        []client.RewindFile{{Path: "main.go", Status: "modified", Added: 2, Deleted: 5}},
		TotalAdded:   2,
		TotalDeleted: 5,
		Patch:        "--- a/main.go\n+++ b/main.go\n@@ -1,5 +1,2 @@\n-old\n+restored\n",
	}, nil
}

func (m *Mock) Publish(ctx context.Context, deliverableID string, opts client.PublishOptions) (*client.Publication, error) {
	ttl := 7 * 86400
	if opts.TTLSeconds != nil && *opts.TTLSeconds > 0 {
		ttl = *opts.TTLSeconds
	}
	s := client.Publication{
		ID:            fmt.Sprintf("share_%d", time.Now().UnixNano()),
		URL:           "https://relay.paddock.ing/s/0123456789abcdef0123456789abcdef",
		ExpiresAt:     time.Now().UTC().Add(time.Duration(ttl) * time.Second),
		DeliverableID: deliverableID,
	}
	m.mu.Lock()
	m.shares = append(m.shares, s)
	m.mu.Unlock()
	return &s, nil
}

func (m *Mock) Publications(ctx context.Context) ([]client.Publication, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shares == nil {
		return []client.Publication{}, nil
	}
	return slices.Clone(m.shares), nil
}

func (m *Mock) Unpublish(ctx context.Context, shareID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.shares {
		if s.ID == shareID {
			m.shares = append(m.shares[:i], m.shares[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("share %s not found", shareID)
}

func (m *Mock) Deadlines(ctx context.Context, projectID string) ([]client.Deadline, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []client.Deadline{}
	for _, ev := range m.events {
		if projectID != "" && ev.ProjectID != projectID {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

func (m *Mock) CreateDeadline(ctx context.Context, ev client.Deadline) (*client.Deadline, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev.ID == "" {
		ev.ID = fmt.Sprintf("ev_%d", time.Now().UnixNano())
	}
	if ev.Status == "" {
		ev.Status = "pending"
	}
	if ev.StartPolicy == "" {
		ev.StartPolicy = "before_deadline"
	}
	if ev.BufferMinutes <= 0 {
		ev.BufferMinutes = 60
	}
	ev.Created = time.Now().UTC()
	ev.Updated = ev.Created
	m.events = append(m.events, ev)
	m.notify(client.Change{Kind: "workspace"})
	return &ev, nil
}

func (m *Mock) UpdateDeadline(ctx context.Context, id string, patch map[string]any) (*client.Deadline, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.events {
		if m.events[i].ID != id {
			continue
		}
		if v, ok := patch["title"].(string); ok {
			m.events[i].Title = v
		}
		if v, ok := patch["description"].(string); ok {
			m.events[i].Description = v
		}
		if v, ok := patch["deliverable_spec"].(string); ok {
			m.events[i].DeliverableSpec = v
		}
		if v, ok := patch["project_id"].(string); ok {
			m.events[i].ProjectID = v
		}
		if v, ok := patch["session_id"].(string); ok {
			m.events[i].SessionID = v
		}
		if v, ok := patch["start_policy"].(string); ok {
			m.events[i].StartPolicy = v
		}
		if v, ok := patch["status"].(string); ok {
			m.events[i].Status = v
		}
		if v, ok := patch["auto_approve"].(bool); ok {
			m.events[i].AutoApprove = v
		}
		switch v := patch["deadline_at"].(type) {
		case time.Time:
			m.events[i].DeadlineAt = v
		case string:
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				m.events[i].DeadlineAt = t
			}
		}
		if v, ok := patch["buffer_minutes"].(int); ok {
			m.events[i].BufferMinutes = v
		}
		m.events[i].Updated = time.Now().UTC()
		out := m.events[i]
		m.notify(client.Change{Kind: "workspace"})
		return &out, nil
	}
	return nil, fmt.Errorf("event %s not found", id)
}

func (m *Mock) DeleteDeadline(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.events {
		if m.events[i].ID == id {
			m.events = append(m.events[:i], m.events[i+1:]...)
			m.notify(client.Change{Kind: "workspace"})
			return nil
		}
	}
	return fmt.Errorf("event %s not found", id)
}

func (m *Mock) SetDeliverableDeadline(ctx context.Context, deliverableID, eventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dlvEvents == nil {
		m.dlvEvents = map[string]string{}
	}
	m.dlvEvents[deliverableID] = eventID
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) ProjectMemory(ctx context.Context, projectID string) (*client.ProjectMemory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return &client.ProjectMemory{
		ProjectID: projectID,
		Path:      ".paddock/MEMORY.md",
		Content:   m.memories[projectID],
	}, nil
}

func (m *Mock) SaveProjectMemory(ctx context.Context, projectID, content string) (*client.ProjectMemory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.memories == nil {
		m.memories = map[string]string{}
	}
	m.memories[projectID] = content
	return &client.ProjectMemory{
		ProjectID: projectID,
		Path:      ".paddock/MEMORY.md",
		Content:   content,
		Updated:   time.Now().UTC(),
	}, nil
}
