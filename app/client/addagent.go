package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AgentAdder is a source that adds an agent to a conversation that runs:
// the person delegating, as the lead of a team could (internal/team's
// POST /v1/sessions/{id}/delegate). A conversation in no team becomes the
// lead of a team of its own with it, so the page reads as a team after.
type AgentAdder interface {
	// AddAgent starts a teammate under in.Parent (an agent of the
	// session's team; the lead when empty), with the task told to it, and
	// returns its session.
	AddAgent(ctx context.Context, sessionID string, in AddAgentInput) (string, error)
}

// AddAgentInput is the new teammate: its program, model, mode, effort and
// machine, an optional name (generated from the task when empty) and what
// it should do (required).
type AddAgentInput struct {
	Program string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Mode    string `json:"mode,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Device  string `json:"device,omitempty"`
	Name    string `json:"name,omitempty"`
	Task    string `json:"task"`
	// Parent is the agent it works under and reports to (default the lead).
	Parent string `json:"parent,omitempty"`
}

var _ AgentAdder = (*Live)(nil)

func (l *Live) AddAgent(ctx context.Context, id string, in AddAgentInput) (string, error) {
	in.Task, in.Name = strings.TrimSpace(in.Task), strings.TrimSpace(in.Name)
	if in.Task == "" {
		return "", errors.New("describe what the agent should do")
	}
	in.Device = l.nodeName(in.Device)
	var out struct {
		Session string `json:"session"`
	}
	if err := l.agentd.doNew(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/delegate", in, &out); err != nil {
		return "", err
	}
	l.notify(Change{Kind: "workspace"})
	l.wake()
	return out.Session, nil
}

var _ AgentAdder = (*Mock)(nil)

// AddAgent on the mock puts a teammate into the session's task, under its
// lead (the first agent of a task with none); it answers after the usual
// delay like any agent given a message.
func (m *Mock) AddAgent(ctx context.Context, id string, in AddAgentInput) (string, error) {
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
	if p := m.agentLocked(lead); p != nil && p.Role != RoleLead {
		p.Role = RoleLead // a solo agent is the lead once it has a teammate
	}
	under := lead
	if p := m.agentLocked(in.Parent); p != nil && p.TaskID == t.ID && p.Role != RoleSubagent && p.Role != RoleHistory {
		under = p.ID
	}
	aid := fmt.Sprintf("%s-add%d", t.ID, 1)
	for k := 2; m.agentLocked(aid) != nil; k++ {
		aid = fmt.Sprintf("%s-add%d", t.ID, k)
	}
	now := time.Now().UTC().Truncate(time.Second)
	prog := nonEmpty(in.Program, from.Program)
	// Named by the person, or left for the sample's role names to give.
	a := Agent{ID: aid, TaskID: t.ID, ParentID: under, Name: in.Name, DelegatedBy: "you", Role: RoleWorker, Program: prog, ProgramName: nonEmpty(mockProgramName(prog), prog),
		Icon: IconFor(prog), Model: in.Model, ModelIcon: IconFor(in.Model), Device: nonEmpty(in.Device, from.Device), Effort: in.Effort,
		Status: StatusStarting, Activity: zh("Starting in a new worktree"), Branch: t.Branch, Started: now, Updated: now,
		TaskDesc: in.Task, Timeline: []Span{{Start: now, Kind: "think", Label: "Start"}}}
	if in.Name != "" {
		a.NameSource = "user"
	}
	m.st.ws.Agents = append(m.st.ws.Agents, a)
	d := &SessionDetail{Agent: a, Task: *t, Models: []ModelOption{{Value: a.Model, Name: a.Model}}}
	m.st.sessions[aid] = d
	m.startTurnLocked(aid, d, PromptInput{Text: in.Task})
	m.notify(Change{Kind: "workspace"})
	return aid, nil
}

// mockProgramName is the name of a program the sample knows.
func mockProgramName(id string) string {
	return map[string]string{"claude": "Claude Code", "codex": "Codex", "antigravity": "Antigravity CLI", "opencode": "OpenCode", "kimi": "Kimi CLI", "qwen": "Qwen Code", "gemini": "Gemini CLI"}[id]
}
