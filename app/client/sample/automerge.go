package sample

import (
	"context"
	"fmt"

	"paddock/app/client"
)

func (m *Mock) HubSwitches(ctx context.Context) (client.HubSwitches, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return client.HubSwitches{AutoMerge: m.autoMerge == nil || *m.autoMerge, AutoClean: m.autoClean == nil || *m.autoClean}, nil
}

func (m *Mock) SetHubSwitches(ctx context.Context, merge, clean *bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if merge != nil {
		v := *merge
		m.autoMerge = &v
	}
	if clean != nil {
		v := *clean
		m.autoClean = &v
	}
	return nil
}

func (m *Mock) SetTeamAutoMerge(ctx context.Context, team string, on *bool) error {
	m.mu.Lock()
	found, lead := false, ""
	set := func(t *client.Task) {
		if t.ID != team {
			return
		}
		found, lead = true, t.Lead
		t.AutoMerge = nil
		if on != nil {
			v := *on
			t.AutoMerge = &v
		}
	}
	for i := range m.st.ws.Tasks {
		set(&m.st.ws.Tasks[i])
	}
	for _, d := range m.st.sessions { // each conversation holds its own copy of the task
		set(&d.Task)
	}
	m.mu.Unlock()
	if !found {
		return fmt.Errorf("no such team: %s", team)
	}
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: lead})
	return nil
}
