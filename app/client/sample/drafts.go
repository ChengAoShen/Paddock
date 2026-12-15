package sample

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/app/client"
)

func (m *Mock) PutDraft(ctx context.Context, d client.Draft) (client.Draft, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	d.Name, d.Duty, d.Task = strings.TrimSpace(d.Name), strings.TrimSpace(d.Duty), strings.TrimSpace(d.Task)
	if d.Program == "" {
		d.Program = "claude"
	}
	if d.Parent != "" {
		if d.Parent == d.ID {
			return d, errors.New("a draft cannot be under itself")
		}
		for p, i := client.FindDraft(&m.st.ws, d.Parent), 0; p != nil && i < 64; i++ {
			if p.ID == d.ID {
				return d, errors.New("a draft cannot be under one of the drafts under it")
			}
			p = client.FindDraft(&m.st.ws, p.Parent)
		}
		if a := client.AgentByID(&m.st.ws, d.Parent); a != nil {
			d.Team = a.TaskID
		} else if p := client.FindDraft(&m.st.ws, d.Parent); p != nil {
			d.Team = p.Team
		} else {
			return d, errors.New("no agent or draft " + d.Parent + " to put it under")
		}
	} else {
		d.Team = ""
		if d.Role == client.DraftAdvisor || d.Role == client.DraftReviewer {
			return d, errors.New("an advisor or a reviewer works for an agent: put it under one")
		}
	}
	d.Repo = ""
	for _, p := range m.st.ws.Projects {
		if d.Dir != "" && p.Path != "" && strings.HasPrefix(filepath.Clean(d.Dir)+"/", filepath.Clean(p.Path)+"/") {
			d.Repo = p.Path
		}
	}
	d.Updated = now
	if d.ID == "" {
		n := len(m.st.ws.Drafts) + 1
		d.ID = "d-" + strconv.Itoa(n)
		for client.FindDraft(&m.st.ws, d.ID) != nil {
			n++
			d.ID = "d-" + strconv.Itoa(n)
		}
		d.Created = now
		m.st.ws.Drafts = append(m.st.ws.Drafts, d)
	} else {
		cur := client.FindDraft(&m.st.ws, d.ID)
		if cur == nil {
			return d, errors.New("no draft " + d.ID)
		}
		d.Created = cur.Created
		*cur = d
	}
	m.notify(client.Change{Kind: "workspace"})
	return d, nil
}

func (m *Mock) DeleteDraft(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := client.FindDraft(&m.st.ws, id)
	if d == nil {
		return errors.New("no draft " + id)
	}
	gone := *d
	for i := range m.st.ws.Drafts {
		if x := &m.st.ws.Drafts[i]; x.Parent == id {
			x.Parent, x.Team = gone.Parent, gone.Team
			if x.Parent == "" && (x.Role == client.DraftAdvisor || x.Role == client.DraftReviewer) {
				x.Role = ""
			}
		}
	}
	m.st.ws.Drafts = slices.DeleteFunc(m.st.ws.Drafts, func(x client.Draft) bool { return x.ID == id })
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

// LaunchDrafts on the mock starts each draft as an agent (parents first):
// a new task for a draft under no one, a member under its parent else; a
// draft's task, when it has one, is its first message.
func (m *Mock) LaunchDrafts(ctx context.Context, ids []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	want := map[string]bool{}
	for _, id := range ids {
		for d, i := client.FindDraft(&m.st.ws, id), 0; d != nil && i < 64; i++ {
			want[d.ID] = true
			d = client.FindDraft(&m.st.ws, d.Parent)
		}
	}
	if len(want) == 0 {
		return errors.New("no drafts to launch")
	}
	depth := func(d client.Draft) int {
		n := 0
		for p := client.FindDraft(&m.st.ws, d.Parent); p != nil && n < 64; p = client.FindDraft(&m.st.ws, p.Parent) {
			n++
		}
		return n
	}
	var order []client.Draft
	for _, d := range m.st.ws.Drafts {
		if want[d.ID] {
			order = append(order, d)
		}
	}
	slices.SortStableFunc(order, func(a, b client.Draft) int { return depth(a) - depth(b) })
	now := time.Now().UTC().Truncate(time.Second)
	became := map[string]string{}
	for _, d := range order {
		parent := d.Parent
		if s, ok := became[parent]; ok {
			parent = s
		}
		if d.Parent == "" && d.Dir == "" {
			return errors.New(nonEmpty(d.Name, d.Program) + ": choose its project or folder")
		}
		aid := "a-" + d.ID
		prog := d.Program
		a := client.Agent{ID: aid, Name: nonEmpty(d.Name, client.KnownProgramName(prog), prog), NameSource: "user", DelegatedBy: "you", Program: prog,
			ProgramName: nonEmpty(client.KnownProgramName(prog), prog), Icon: client.IconFor(prog), Model: d.Model, ModelIcon: client.IconFor(d.Model),
			Device: nonEmpty(d.Device, "Studio Mac"), Effort: d.Effort, Mode: d.Mode, Status: client.StatusIdle, TaskDesc: d.Task, Started: now, Updated: now}
		if prog == "claude" {
			a.Icon = "claudecode"
		}
		var t *client.Task
		if parent == "" {
			proj := client.DraftProject(&m.st.ws, d)
			if !slices.ContainsFunc(m.st.ws.Projects, func(p client.Project) bool { return p.ID == proj }) {
				path := strings.TrimPrefix(proj, "p:")
				m.st.ws.Projects = append(m.st.ws.Projects, client.Project{ID: proj, Name: filepath.Base(path), Path: path})
			}
			m.st.ws.Tasks = append(m.st.ws.Tasks, client.Task{ID: "t-" + d.ID, ProjectID: proj, Title: nonEmpty(d.Name, d.Task, "Draft team"),
				Status: client.StatusIdle, Template: "solo", Lead: aid, Created: now, Updated: now})
			t = &m.st.ws.Tasks[len(m.st.ws.Tasks)-1]
			a.Role = client.RoleLead
		} else {
			p := m.agentLocked(parent)
			if p == nil {
				return errors.New("the agent it is under has not started")
			}
			t = m.taskLocked(p.TaskID)
			if t == nil {
				return errors.New("no task " + p.TaskID)
			}
			if t.Template == "solo" {
				t.Template = "lead-workers"
			}
			a.ParentID = p.ID
			a.Role = client.RoleWorker
			if d.Role == client.DraftAdvisor {
				a.Role = client.RoleAdvisor
				t.Advisor = &client.TaskAdvisor{Session: aid, Program: prog, Model: d.Model, Status: client.StatusIdle, ReviewDone: true, Cap: 5, Rounds: 2}
			}
			if d.Role == client.DraftReviewer {
				t.Reviews = append(t.Reviews, client.ReviewRule{Of: p.ID, By: aid, Rounds: client.DefaultReviewRounds})
			}
		}
		a.TaskID, a.Branch = t.ID, t.Branch
		m.st.ws.Agents = append(m.st.ws.Agents, a)
		sd := &client.SessionDetail{Agent: a, Task: *t, Models: []client.ModelOption{{Value: a.Model, Name: a.Model}}}
		m.st.sessions[aid] = sd
		if d.Task != "" {
			m.startTurnLocked(aid, sd, client.PromptInput{Text: d.Task})
		}
		became[d.ID] = aid
		for i := range m.st.ws.Drafts {
			if x := &m.st.ws.Drafts[i]; x.Parent == d.ID {
				x.Parent, x.Team = aid, t.ID
			}
		}
		m.st.ws.Drafts = slices.DeleteFunc(m.st.ws.Drafts, func(x client.Draft) bool { return x.ID == d.ID })
	}
	m.notify(client.Change{Kind: "workspace"})
	return nil
}
