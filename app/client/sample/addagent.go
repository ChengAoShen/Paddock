package sample

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"paddock/app/client"
)

// AddAgent on the mock puts a teammate into the session's task, under its
// lead (the first agent of a task with none); it answers after the usual
// delay like any agent given a message.
func (m *Mock) AddAgent(ctx context.Context, id string, in client.AddAgentInput) (string, error) {
	in.Task = strings.TrimSpace(in.Task)
	if in.Task == "" {
		return "", errors.New("describe what the agent should do")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	from := m.agentLocked(id)
	if from == nil {
		return "", errors.New("no session " + id)
	}
	t := m.taskLocked(from.TaskID)
	if t == nil {
		return "", errors.New("no task " + from.TaskID)
	}
	lead := t.Lead
	if lead == "" {
		lead = from.ID
		for _, a := range m.st.ws.Agents {
			if a.TaskID == t.ID && a.ParentID == "" {
				lead = a.ID
				break
			}
		}
		t.Lead = lead
	}
	if p := m.agentLocked(lead); p != nil && p.Role != client.RoleLead {
		p.Role = client.RoleLead // a solo agent is the lead once it has a teammate
	}
	under := lead
	if p := m.agentLocked(in.Parent); p != nil && p.TaskID == t.ID && p.Role != client.RoleSubagent && p.Role != client.RoleHistory {
		under = p.ID
	}
	aid := fmt.Sprintf("%s-add%d", t.ID, 1)
	for k := 2; m.agentLocked(aid) != nil; k++ {
		aid = fmt.Sprintf("%s-add%d", t.ID, k)
	}
	now := time.Now().UTC().Truncate(time.Second)
	prog := nonEmpty(in.Program, from.Program)
	// Named by the person, or left for the sample's role names to give.
	a := client.Agent{ID: aid, TaskID: t.ID, ParentID: under, Name: in.Name, DelegatedBy: "you", Role: client.RoleWorker, Program: prog, ProgramName: nonEmpty(client.KnownProgramName(prog), prog),
		Icon: client.IconFor(prog), Model: in.Model, ModelIcon: client.IconFor(in.Model), Device: nonEmpty(in.Device, from.Device), Effort: in.Effort,
		Status: client.StatusStarting, Activity: client.Zh("Starting in a new worktree"), Branch: t.Branch, Started: now, Updated: now,
		TaskDesc: in.Task, Timeline: []client.Span{{Start: now, Kind: "think", Label: "Start"}}}
	if in.Name != "" {
		a.NameSource = "user"
	}
	m.st.ws.Agents = append(m.st.ws.Agents, a)
	d := &client.SessionDetail{Agent: a, Task: *t, Models: []client.ModelOption{{Value: a.Model, Name: a.Model}}}
	m.st.sessions[aid] = d
	m.startTurnLocked(aid, d, client.PromptInput{Text: in.Task})
	m.notify(client.Change{Kind: "workspace"})
	return aid, nil
}
