package sample

import (
	"context"
	"fmt"
	"time"

	"paddock/app/client"
)

func (m *Mock) AskSide(ctx context.Context, id string, in client.PromptInput) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil || m.st.sessions[id] == nil {
		return "", fmt.Errorf("no session %s", id)
	}
	if m.sides == nil {
		m.sides = map[string]*client.SideThread{}
	}
	st := m.sides[id]
	if st == nil {
		st = &client.SideThread{SessionID: id + "-side", Parent: id, Status: client.StatusIdle}
		m.sides[id] = st
	}
	add := func(it client.Item) {
		it.ID = fmt.Sprintf("%s-x%d", st.SessionID, len(st.Items)+1)
		if it.Time.IsZero() {
			it.Time = time.Now().UTC()
		}
		st.Items = append(st.Items, it)
	}
	add(m.userItem(in, false))
	st.Questions++
	st.Busy, st.Status, st.Updated = true, client.StatusRunning, time.Now().UTC()
	n := st.Questions
	m.notify(client.Change{Kind: "session", SessionID: st.SessionID})
	go func() {
		select {
		case <-time.After(m.delay):
		case <-m.closed:
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.sides[id] != st || st.Questions != n {
			return // cleared, or asked again meanwhile
		}
		name, doing := "", ""
		if a := m.agentLocked(id); a != nil {
			name, doing = a.Name, a.Activity
		}
		add(client.Item{Kind: "tool", Duration: 0.4, Tool: &client.ToolCall{ID: fmt.Sprintf("side-read-%d", n), Title: client.Zh("Read the conversation so far"), Kind: "read", Status: "completed"}})
		text := fmt.Sprintf(client.Zh("%s is still at it: %s. Nothing was changed to answer this, and the main conversation goes on as it was."), name, doing)
		if doing == "" {
			text = fmt.Sprintf(client.Zh("%s is waiting for the next instruction. Nothing was changed to answer this."), name)
		}
		add(client.Item{Kind: "agent", Text: text})
		st.Busy, st.Status, st.Updated = false, client.StatusIdle, time.Now().UTC()
		m.notify(client.Change{Kind: "session", SessionID: st.SessionID})
	}()
	return st.SessionID, nil
}

func (m *Mock) Side(ctx context.Context, id string) (*client.SideThread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.sides[id]
	if st == nil {
		return nil, nil
	}
	return clone(st), nil
}

func (m *Mock) EndSide(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.sides[id]
	if st == nil {
		return fmt.Errorf("no side thread")
	}
	delete(m.sides, id)
	m.notify(client.Change{Kind: "session", SessionID: st.SessionID})
	return nil
}

// ContinueSide forks the session; the fork has the side conversation
// after the main one.
func (m *Mock) ContinueSide(ctx context.Context, id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.sides[id]
	a := m.agentLocked(id)
	if st == nil || a == nil {
		return "", fmt.Errorf("no side thread")
	}
	nid, err := m.copySessionLocked(a, "", "", "", "fork")
	if err != nil {
		return "", err
	}
	d := m.st.sessions[nid]
	d.Items = append(d.Items, client.Item{ID: nid + "-side", Kind: "notice", Time: time.Now().UTC(), Text: client.Zh("The side conversation, carried over:")})
	for _, it := range st.Items {
		it.ID = nid + "-" + it.ID
		d.Items = append(d.Items, it)
	}
	delete(m.sides, id)
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: st.SessionID})
	return nid, nil
}
