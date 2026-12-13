package team

import (
	"path/filepath"
	"sort"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// SnapshotVersion is the version of GET /v1/snapshot's shape. Bump it when
// a field changes meaning; the App reads older Hubs its own way.
const SnapshotVersion = 1

// Snapshot is every project, task and agent, built once from agentd and
// store; every state in it comes from internal/agents
// (docs/DESIGN-代码结构.md, B2).
type Snapshot struct {
	Version  int              `json:"version"`
	Built    time.Time        `json:"built"`
	Projects []agents.Project `json:"projects"`
	Tasks    []agents.Task    `json:"tasks"`
	Agents   []agents.Agent   `json:"agents"`
}

// process is the program's status of a session: agentd's live meta when
// the session is known there, else the store row. It is the one source
// selection behind every state (it replaces Hub.liveStatus and the
// advisor's own lookup).
func process(x store.Session, meta *agentd.Meta) string {
	if meta != nil && x.Kind != store.KindSubagent {
		return meta.Status
	}
	return x.Status
}

// meta is agentd's meta of a session, nil when agentd does not know it.
func (h *Hub) meta(id string) *agentd.Meta {
	if m, err := h.m.Session(id); err == nil {
		return &m
	}
	return nil
}

// agentState is a session's agents.State by id: its store row when there is
// one, agentd's meta, and approvals pending for it.
func (h *Hub) agentState(id string, meta *agentd.Meta, approvals int) agents.State {
	x, err := h.db.Session(id)
	if err != nil {
		x = store.Session{ID: id, Kind: store.KindAgent}
		if meta != nil {
			switch {
			case meta.SideOf != "":
				x.Kind = store.KindSide
			case meta.Role == agentd.RoleSecretary:
				x.Kind = store.KindSecretary
			case meta.Role == agentd.RoleAdvisor:
				x.Kind = store.KindAdvisor
			}
		}
	}
	return agents.StateOf(signals(x, meta, approvals))
}

// signals gathers what agents.StateOf reads for a session. meta is nil
// when agentd does not know the session.
func signals(x store.Session, meta *agentd.Meta, approvals int) agents.Signals {
	in := agents.Signals{
		Process:   process(x, meta),
		Approvals: approvals,
		Report:    x.ReportStatus,
		HandedOff: x.Status == agents.ProcHandedOff,
	}
	if x.Kind == store.KindSubagent {
		in.Sub, in.SubStatus = true, x.Status
	}
	if meta != nil {
		in.Turns, in.Background = meta.Turns, meta.Background
		if meta.Outage != nil {
			in.Outage, in.OutageRunning = true, meta.Outage.Running
		}
	}
	return in
}

// roleOf places a store row among agents' roles (矛盾清单, 角色对照).
func roleOf(x store.Session) (agents.Role, agents.Life) {
	switch {
	case x.Status == agents.ProcHandedOff:
		return agents.RoleHistory, agents.LifeTask
	case x.Kind == store.KindSubagent:
		return agents.RoleHelper, agents.LifeTask
	case x.Kind == store.KindAdvisor || x.Kind == store.KindSecretary:
		return agents.RoleResident, agents.LifeResident
	case x.Kind == store.KindSide:
		return agents.RoleSide, agents.LifeTask
	case x.Role == "lead":
		return agents.RoleLead, agents.LifeTask
	case x.Role == "reviewer":
		return agents.RoleReviewer, agents.LifeTask
	}
	return agents.RoleWorker, agents.LifeTask
}

// sources is what one build reads from agentd: metas by id and pending
// approvals by session.
type sources struct {
	metas     map[string]*agentd.Meta
	approvals map[string]int
}

func (h *Hub) sources() sources {
	src := sources{metas: map[string]*agentd.Meta{}, approvals: map[string]int{}}
	if ms, err := h.m.Sessions(); err == nil {
		for i := range ms {
			src.metas[ms[i].ID] = &ms[i]
		}
	}
	for _, a := range h.m.Approvals() {
		src.approvals[a.Session]++
	}
	return src
}

// agentOf is a store row as an agents.Agent.
func (src sources) agentOf(x store.Session, task, project string) agents.Agent {
	meta := src.metas[x.ID]
	role, life := roleOf(x)
	a := agents.Agent{ID: x.ID, Task: task, Project: project, Parent: x.Parent, Role: role, Life: life,
		Name: firstNonEmpty(x.Name, x.Title, x.ID), Program: x.Agent, Model: x.Model, Device: device(x),
		Dir: x.Dir, Worktree: x.Worktree, Branch: x.Branch, Waiting: src.approvals[x.ID], Since: x.Updated}
	in := signals(x, meta, src.approvals[x.ID])
	a.State = agents.StateOf(in)
	if meta != nil {
		a.Background = meta.Background
		if a.Model == "" {
			a.Model = meta.Model
		}
		if a.Dir == "" {
			a.Dir = meta.Dir
		}
	}
	return a
}

// Snapshot builds every project, task and agent once. Hidden sessions and
// merged teams are left out, as on the board.
func (h *Hub) Snapshot() Snapshot {
	snap := Snapshot{Version: SnapshotVersion, Built: time.Now().UTC(),
		Projects: []agents.Project{}, Tasks: []agents.Task{}, Agents: []agents.Agent{}}
	src := h.sources()
	hidden := map[string]bool{}
	if ids, err := h.db.Hidden(); err == nil {
		for _, id := range ids {
			hidden[id] = true
		}
	}
	if ps, err := h.db.Projects(); err == nil {
		for _, p := range ps {
			snap.Projects = append(snap.Projects, agents.Project{ID: p.ID, Name: p.Name, Repo: p.Repo})
		}
	}
	seen := map[string]bool{}
	teams, _ := h.db.Teams()
	for _, t := range teams {
		if t.Status == statusMerged {
			continue
		}
		task := agents.Task{ID: firstNonEmpty(t.Task, t.ID), Lead: t.Lead, Title: t.Name, Since: t.Updated}
		if info, err := h.db.Task(t.Task); err == nil {
			task.Project, task.Title = info.Project, firstNonEmpty(info.Title, t.Name)
		}
		rows, _ := h.db.TeamSessions(t.ID)
		var members []agents.Agent
		for _, x := range rows {
			seen[x.ID] = true
			if hidden[x.ID] {
				continue
			}
			a := src.agentOf(x, task.ID, task.Project)
			members = append(members, a)
			snap.Agents = append(snap.Agents, a)
		}
		task.State = agents.TaskState(members, !h.acceptedAt(t.ID).IsZero(), t.Status == "done")
		snap.Tasks = append(snap.Tasks, task)
	}
	// Sessions in no team: solo conversations, the secretary, side threads.
	rows, _ := h.db.Sessions()
	for _, x := range rows {
		if seen[x.ID] || hidden[x.ID] || x.Team != "" {
			continue
		}
		seen[x.ID] = true
		a := src.agentOf(x, "", "")
		if x.Kind == store.KindAgent && x.Parent == "" {
			// a solo conversation is its own task (app/client/live.go:609)
			a.Task = x.ID
			in := signals(x, src.metas[x.ID], src.approvals[x.ID])
			snap.Tasks = append(snap.Tasks, agents.Task{ID: x.ID, Lead: x.ID, Title: firstNonEmpty(x.Title, x.Name),
				Since: x.Updated, State: agents.TaskState([]agents.Agent{a}, false, agents.SoloDone(in))})
		}
		snap.Agents = append(snap.Agents, a)
	}
	// agentd sessions the store has no row for yet.
	ids := make([]string, 0, len(src.metas))
	for id := range src.metas {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		meta := src.metas[id]
		if seen[id] || hidden[id] {
			continue
		}
		x := store.Session{ID: id, Kind: store.KindAgent, Agent: meta.Agent, Model: meta.Model, Dir: meta.Dir,
			Worktree: meta.Worktree, Branch: meta.Branch, Title: meta.Title, Device: meta.Node, Updated: meta.Updated}
		switch {
		case meta.SideOf != "":
			x.Kind, x.Parent = store.KindSide, meta.SideOf
		case meta.Role == agentd.RoleSecretary:
			x.Kind = store.KindSecretary
		case meta.Role == agentd.RoleAdvisor:
			x.Kind = store.KindAdvisor
		}
		a := src.agentOf(x, "", "")
		if a.Name == id && meta.Title == "" {
			a.Name = filepath.Base(meta.Dir)
		}
		snap.Agents = append(snap.Agents, a)
	}
	return snap
}
