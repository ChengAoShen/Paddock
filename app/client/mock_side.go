package client

import (
	"context"
	"fmt"
	"time"
)

// The mock's side questions: a side thread per session that answers each
// question with canned text after a moment, having "read" something (a
// read-only tool call), and never touches the session's own conversation.

func (m *Mock) AskSide(ctx context.Context, id string, in PromptInput) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil || m.st.sessions[id] == nil {
		return "", fmt.Errorf("no session %s", id)
	}
	if m.sides == nil {
		m.sides = map[string]*SideThread{}
	}
	st := m.sides[id]
	if st == nil {
		st = &SideThread{SessionID: id + "-side", Parent: id, Status: StatusIdle}
		m.sides[id] = st
	}
	add := func(it Item) {
		it.ID = fmt.Sprintf("%s-x%d", st.SessionID, len(st.Items)+1)
		if it.Time.IsZero() {
			it.Time = time.Now().UTC()
		}
		st.Items = append(st.Items, it)
	}
	add(m.userItem(in, false))
	st.Questions++
	st.Busy, st.Status, st.Updated = true, StatusRunning, time.Now().UTC()
	n := st.Questions
	m.notify(Change{Kind: "session", SessionID: st.SessionID})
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
		add(Item{Kind: "tool", Duration: 0.4, Tool: &ToolCall{ID: fmt.Sprintf("side-read-%d", n), Title: zh("Read the conversation so far"), Kind: "read", Status: "completed"}})
		text := fmt.Sprintf(zh("%s is still at it: %s. Nothing was changed to answer this, and the main conversation goes on as it was."), name, doing)
		if doing == "" {
			text = fmt.Sprintf(zh("%s is waiting for the next instruction. Nothing was changed to answer this."), name)
		}
		add(Item{Kind: "agent", Text: text})
		st.Busy, st.Status, st.Updated = false, StatusIdle, time.Now().UTC()
		m.notify(Change{Kind: "session", SessionID: st.SessionID})
	}()
	return st.SessionID, nil
}

func (m *Mock) Side(ctx context.Context, id string) (*SideThread, error) {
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
	m.notify(Change{Kind: "session", SessionID: st.SessionID})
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
	d.Items = append(d.Items, Item{ID: nid + "-side", Kind: "notice", Time: time.Now().UTC(), Text: zh("The side conversation, carried over:")})
	for _, it := range st.Items {
		it.ID = nid + "-" + it.ID
		d.Items = append(d.Items, it)
	}
	delete(m.sides, id)
	m.notify(Change{Kind: "workspace"})
	m.notify(Change{Kind: "session", SessionID: st.SessionID})
	return nid, nil
}

var _ SideOps = (*Mock)(nil)
