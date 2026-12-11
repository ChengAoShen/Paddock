package client

import (
	"context"
	"fmt"
	"slices"
)

// The sample's attaching (TeamAPI): the agents move between the sample's tasks as
// agentd moves them between teams (internal/team/attach.go).

func (m *Mock) AttachAgent(ctx context.Context, id, parent string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := CanAttach(&m.st.ws, id, parent); err != nil {
		return err
	}
	a, p := *m.agentLocked(id), *m.agentLocked(parent)
	from, to := a.TaskID, p.TaskID
	// What moves: a's subtree; its whole task when a leads it.
	moving := map[string]bool{id: true}
	whole := from != to && m.taskLocked(from) != nil && m.taskLocked(from).Lead == id
	for grew := true; grew; {
		grew = false
		for _, x := range m.st.ws.Agents {
			if !moving[x.ID] && (moving[x.ParentID] || whole && x.TaskID == from) {
				moving[x.ID], grew = true, true
			}
		}
	}
	taken := map[string]bool{}
	for _, x := range m.st.ws.Agents {
		if x.TaskID == to && !moving[x.ID] {
			taken[x.Name] = true
		}
	}
	for i := range m.st.ws.Agents {
		x := &m.st.ws.Agents[i]
		if !moving[x.ID] {
			continue
		}
		x.TaskID = to
		if x.ID == id {
			x.ParentID = parent
			if x.Role == RoleLead {
				x.Role = RoleWorker
			}
		}
		if x.Role != RoleSubagent {
			x.Name = uniqueMockName(taken, x.Name)
		}
		taken[x.Name] = true
	}
	if t := m.taskLocked(to); t != nil && t.Template == "solo" {
		t.Template = "lead-workers"
	}
	if whole {
		m.st.ws.Tasks = slices.DeleteFunc(m.st.ws.Tasks, func(t Task) bool { return t.ID == from })
		for i := range m.st.ws.Messages {
			if m.st.ws.Messages[i].TaskID == from {
				m.st.ws.Messages[i].TaskID = to
			}
		}
	}
	a = *m.agentLocked(id)
	what := a.Name + " now works under " + p.Name
	m.addItemLocked(id, Item{Kind: "notice", Text: what})
	m.addItemLocked(parent, Item{Kind: "notice", Text: what})
	m.recomputeTasksLocked()
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) DetachAgent(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !CanDetach(&m.st.ws, id) {
		return fmt.Errorf("%s works under no one", id)
	}
	a := m.agentLocked(id)
	from := a.TaskID
	old := m.taskLocked(from)
	moving := map[string]bool{id: true}
	for grew := true; grew; {
		grew = false
		for _, x := range m.st.ws.Agents {
			if !moving[x.ID] && moving[x.ParentID] {
				moving[x.ID], grew = true, true
			}
		}
	}
	nt := Task{ID: fmt.Sprintf("t-%s-own", id), Title: a.Name, Status: a.Status, Branch: a.Branch, Template: "solo", Lead: id,
		Created: a.Started, Updated: a.Updated}
	if old != nil {
		nt.ProjectID = old.ProjectID
		nt.Title = old.Title + " · " + a.Name
	}
	if len(moving) > 1 {
		nt.Template = "lead-workers"
	}
	m.st.ws.Tasks = append(m.st.ws.Tasks, nt)
	for i := range m.st.ws.Agents {
		x := &m.st.ws.Agents[i]
		if moving[x.ID] {
			x.TaskID = nt.ID
		}
	}
	a = m.agentLocked(id)
	a.ParentID, a.Role = "", RoleLead
	m.addItemLocked(id, Item{Kind: "notice", Text: a.Name + " works on its own now"})
	m.recomputeTasksLocked()
	m.notify(Change{Kind: "workspace"})
	return nil
}

// uniqueMockName is name, numbered when taken.
func uniqueMockName(taken map[string]bool, name string) string {
	if !taken[name] {
		return name
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s-%d", name, i); !taken[n] {
			return n
		}
	}
}
