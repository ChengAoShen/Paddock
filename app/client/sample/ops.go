package sample

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"time"

	"paddock/app/client"
)

var programIcon = map[string][2]string{
	"claude": {"Claude Code", "claudecode"}, "codex": {"Codex", "codex"}, "antigravity": {"Antigravity CLI", "antigravity"},
	"opencode": {"OpenCode", "opencode"}, "kimi": {"Kimi CLI", "kimi"}, "qwen": {"Qwen Code", "qwen"}, "gemini": {"Gemini CLI", "geminicli"},
}

// copySessionLocked makes a new agent in the same task from src.
func (m *Mock) copySessionLocked(src *client.Agent, agent, model, name, origin string) (string, error) {
	d := m.st.sessions[src.ID]
	if d == nil {
		return "", fmt.Errorf("no session %s", src.ID)
	}
	n := *src
	n.ID = fmt.Sprintf("%s-%s%d", src.ID, origin, len(m.st.ws.Agents)+1)
	n.ParentID = src.ID
	n.Role = client.RoleWorker
	n.Name = name
	if n.Name == "" {
		n.Name = src.Name + " (" + origin + ")"
	}
	n.NameSource, n.DelegatedBy, n.TaskDesc = "", "", "" // named anew (names.go)
	if agent != "" {
		if p, ok := programIcon[agent]; ok {
			n.Program, n.ProgramName, n.Icon = agent, p[0], p[1]
		}
	}
	if model != "" {
		n.Model, n.ModelIcon = model, client.IconFor(model)
	}
	now := time.Now().UTC()
	n.Status, n.Activity, n.Turns, n.Started, n.Updated, n.Timeline = client.StatusIdle, "Forked; waiting for a prompt", 0, now, now, nil
	n.Branch = src.Branch + "-" + origin
	m.st.ws.Agents = append(m.st.ws.Agents, n)
	nd := clone(d)
	nd.Agent = n
	nd.Items = append(nd.Items, client.Item{ID: n.ID + "-o", Kind: "notice", Time: now, Text: fmt.Sprintf("%s from %s's conversation (%d messages carried over)", origin, src.Name, len(d.Items))})
	nd.Busy = false
	m.st.sessions[n.ID] = nd
	return n.ID, nil
}

func (m *Mock) Fork(ctx context.Context, id string, in client.ForkInput) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return "", fmt.Errorf("no session %s", id)
	}
	nid, err := m.copySessionLocked(a, in.Agent, in.Model, in.Name, "fork")
	if err == nil {
		m.notify(client.Change{Kind: "workspace"})
	}
	return nid, err
}

func (m *Mock) Handoff(ctx context.Context, id string, in client.HandoffInput) (string, error) {
	if in.Agent == "" {
		return "", errors.New("hand off to which agent?")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return "", fmt.Errorf("no session %s", id)
	}
	nid, err := m.copySessionLocked(a, in.Agent, in.Model, a.Name, "handoff")
	if err != nil {
		return "", err
	}
	a = m.agentLocked(id)
	a.Status, a.Activity = client.StatusStopped, "Handed off"
	if n := m.agentLocked(nid); n != nil {
		n.Role, n.ParentID = a.Role, a.ParentID
		a.HandedTo, a.HandedToName = nid, n.ProgramName
	}
	m.addItemLocked(id, client.Item{Kind: "notice", Text: "Handed off to " + programIcon[in.Agent][0]})
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	return nid, nil
}

func (m *Mock) Rewind(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[id]
	if d == nil {
		return fmt.Errorf("no session %s", id)
	}
	for i := len(d.Items) - 1; i >= 0; i-- {
		if d.Items[i].Kind == "user" {
			d.Items = d.Items[:i]
			m.addItemLocked(id, client.Item{Kind: "checkpoint", Text: "Rewound the last turn; files restored"})
			m.notify(client.Change{Kind: "session", SessionID: id})
			return nil
		}
	}
	return errors.New("nothing to undo")
}

// RewindTo drops the user message itemID and everything after it.
func (m *Mock) RewindTo(ctx context.Context, id, itemID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[id]
	if d == nil {
		return fmt.Errorf("no session %s", id)
	}
	for i, it := range d.Items {
		if it.ID == itemID && it.Kind == "user" {
			d.Items = d.Items[:i]
			m.addItemLocked(id, client.Item{Kind: "checkpoint", Text: "Rewound to a message; files restored"})
			m.notify(client.Change{Kind: "session", SessionID: id})
			return nil
		}
	}
	return errors.New("no such message")
}

func (m *Mock) Merge(ctx context.Context, taskID string, sessions []string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil || t.Lead == "" {
		return "", fmt.Errorf("no task %s with a lead", taskID)
	}
	m.addItemLocked(t.Lead, client.Item{Kind: "user", Text: fmt.Sprintf("Merge the branches of %d sessions: compare them and keep the best of each.", len(sessions))})
	if a := m.agentLocked(t.Lead); a != nil {
		a.Status, a.Activity = client.StatusRunning, "Merging branches"
	}
	m.notify(client.Change{Kind: "workspace"})
	return t.Lead, nil
}

func (m *Mock) SendTeam(ctx context.Context, taskID, to, text string, files ...client.FileInput) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil {
		return fmt.Errorf("no task %s", taskID)
	}
	if to == "" {
		to = t.Lead
	}
	// The sample keeps the files as data: URLs, as the Hub keeps them as
	// attachments.
	var ats []client.Attachment
	for _, f := range files {
		b, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			return fmt.Errorf("%s: %v", f.Name, err)
		}
		mt := client.FileMime(f.Name, b)
		ats = append(ats, client.Attachment{Mime: mt, URL: "data:" + mt + ";base64," + f.Data})
	}
	m.st.ws.Messages = append(m.st.ws.Messages, client.TeamMessage{ID: "m" + strconv.Itoa(len(m.st.ws.Messages)+1), TaskID: taskID, From: "you", To: to, Text: text, Attachments: ats, Time: time.Now().UTC(), Kind: "message"})
	t.Accepted = time.Time{} // new work: no longer accepted, as the Hub does
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) StopTask(ctx context.Context, taskID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.st.ws.Agents {
		a := &m.st.ws.Agents[i]
		if a.TaskID == taskID && a.Status != client.StatusDone {
			a.Status, a.Activity = client.StatusStopped, "Stopped"
		}
	}
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

// AgentSays adds a team message from agent from to the person, as the
// Hub's bus would bring it (tests and pictures of the inbox).
func (m *Mock) AgentSays(taskID, from, text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st.ws.Messages = append(m.st.ws.Messages, client.TeamMessage{ID: "m" + strconv.Itoa(len(m.st.ws.Messages)+1), TaskID: taskID, From: from, To: "you", Text: text, Time: time.Now().UTC()})
	m.notify(client.Change{Kind: "workspace"})
}

// AcceptTask marks a sample task accepted (验收), or takes that back.
func (m *Mock) AcceptTask(ctx context.Context, taskID string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.taskLocked(taskID)
	if t == nil {
		return fmt.Errorf("no task %s", taskID)
	}
	t.Accepted = time.Time{}
	if on {
		t.Accepted = time.Now().UTC().Truncate(time.Second)
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}
