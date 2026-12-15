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
// a field changes meaning; the App reads older Hubs its own way
// (app/client/oldhub.go).
//
//	1  0.0.20  projects, tasks and agents with their states
//	2  0.0.22  the Needs-You queue (attention) and its one number
const SnapshotVersion = 2

// Snapshot is every project, task and agent, built once from agentd and
// store; every state in it comes from internal/agents
// (docs/DESIGN-代码结构.md, B2). With them comes the Needs-You queue, so
// the App reads states, counts and what waits for the person in one
// answer and works none of them out itself.
type Snapshot struct {
	Version  int              `json:"version"`
	Built    time.Time        `json:"built"`
	Projects []agents.Project `json:"projects"`
	Tasks    []agents.Task    `json:"tasks"`
	Agents   []agents.Agent   `json:"agents"`
	// Attention is the Needs-You queue (GET /v1/attention's answer) and
	// NeedsYou its one number (NeedsYouCount).
	Attention []AttentionItem `json:"attention"`
	NeedsYou  int             `json:"needs_you"`
}

// process is the program's status of a session, the one place it is read
// (docs/DESIGN-代码结构.md 六): a sub-agent's from its row (the team layer
// follows it), any other session's from agentd's meta. The store keeps no
// copy of an agentd session's status, so none can say running after its
// program is gone; a session agentd does not know (its files gone) is
// exited, or what the team layer recorded of it (handed_off, imported).
func process(x store.Session, meta *agentd.Meta) string {
	switch {
	case x.Kind == store.KindSubagent:
		return x.Status
	case meta != nil:
		return meta.Status
	case store.OwnStatus(x.Kind, x.Status):
		return x.Status
	}
	return agentd.StatusExited
}

// shownStatus is the status a session row carries when the Hub hands it
// out (conversation records, team members): what the team layer recorded
// of it when it owns that (store.OwnStatus: handed_off, imported, a
// sub-agent's), else process.
func shownStatus(x store.Session, meta *agentd.Meta) string {
	if store.OwnStatus(x.Kind, x.Status) {
		return x.Status
	}
	return process(x, meta)
}

// liveStatuses is agentd's status of every session it knows (this
// machine's and the nodes'), by id: the conversation list reads its
// statuses from it (store.ConvFilter.Live).
func (h *Hub) liveStatuses() map[string]string {
	out := map[string]string{}
	for _, m := range h.metas() {
		out[m.ID] = m.Status
	}
	return out
}

// metas is agentd's meta of every session it knows: with Meta, how the
// team layer reads what agentd keeps.
func (h *Hub) metas() []agentd.Meta {
	ms, _ := h.m.Sessions()
	h.fixMu.Lock()
	for _, f := range h.fixtures {
		ms = append(ms, f)
	}
	h.fixMu.Unlock()
	return ms
}

// Meta is agentd's Meta of a session, nil when agentd does not know it.
func (h *Hub) Meta(id string) *agentd.Meta {
	h.fixMu.Lock()
	f, ok := h.fixtures[id]
	h.fixMu.Unlock()
	if ok {
		return &f
	}
	if m, err := h.m.Session(id); err == nil {
		return &m
	}
	return nil
}

// AgentState is a session's agents.State by id: its store row when there is
// one, agentd's meta, and approvals pending for it.
func (h *Hub) AgentState(id string, meta *agentd.Meta, approvals int) agents.State {
	x, err := h.db.Session(id)
	if err != nil {
		x = store.Session{ID: id, Kind: store.KindAgent}
		if meta != nil {
			x.Kind = storeKind(*meta)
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
	delegated map[string]int
}

func (h *Hub) sources() sources {
	src := sources{metas: map[string]*agentd.Meta{}, approvals: map[string]int{}, delegated: map[string]int{}}
	ms := h.metas()
	for i := range ms {
		src.metas[ms[i].ID] = &ms[i]
	}
	for _, a := range h.m.Approvals() {
		if h.approvalDelegator(a) == "" {
			src.approvals[a.Session]++
		} else {
			src.delegated[a.Session]++
		}
	}
	return src
}

// agentOf is a store row as an agents.Agent. Its Doing is filled by the
// Hub (doing).
func (src sources) agentOf(x store.Session, task, project string) agents.Agent {
	meta := src.metas[x.ID]
	role, life := roleOf(x)
	a := agents.Agent{ID: x.ID, Task: task, Project: project, Parent: x.Parent, Role: role, Life: life,
		Name: FirstNonEmpty(x.Name, x.Title, x.ID), Program: x.Agent, Model: x.Model, Device: DeviceOf(x),
		Dir: x.Dir, Worktree: x.Worktree, Branch: x.Branch, Since: x.Updated}
	in := signals(x, meta, src.approvals[x.ID])
	if in.Process == agents.ProcWaiting && src.delegated[x.ID] > 0 && in.Approvals == 0 {
		in.Process = agents.ProcRunning
	}
	a.State = agents.StateOf(in)
	a.Waiting = agents.ItemsOf(in)         // 矛盾 8: what outranks the lead's done
	a.Background = agents.BackgroundOf(in) // 矛盾 3: only while the program runs
	if meta != nil {
		if a.Model == "" {
			a.Model = meta.Model
		}
		if a.Dir == "" {
			a.Dir = meta.Dir
		}
	}
	return a
}

// doing is an agent's one line: its latest tool call title while it has
// one (in memory, ingest.go), else its last report's summary.
func (h *Hub) doing(x store.Session) string {
	return FirstNonEmpty(h.stepOf(x.ID), FirstLine(x.ReportSummary, 120))
}

// step is a task's place: its team's live workflow run (stage or round),
// else its lead's plan (entries completed of entries).
func (h *Hub) step(t *agents.Task, runs map[string][2]int, team string) {
	if p, ok := runs[team]; ok && team != "" {
		t.Step, t.Of = p[0], p[1]
		return
	}
	if done, of, ok := h.planProgress(t.Lead); ok {
		t.Step, t.Of = done, of
	}
}

// Snapshot builds every project, task and agent once. Archived and deleted
// sessions and merged teams are left out, as on the board. It reads the
// store with a fixed number of queries whatever the number of teams
// (projects, teams, tasks, sessions, their projects, hidden ids, accepted
// marks): BenchmarkSnapshot.
func (h *Hub) Snapshot() Snapshot {
	s := h.buildSnapshot(h.db)
	s.Attention = h.Attention()
	s.NeedsYou = NeedsYouCount(s.Attention)
	return s
}

// snapStore is all a snapshot reads from the store: each method is one
// query, and the build calls each once (TestSnapshotQueries).
type snapStore interface {
	Hidden() ([]string, error)
	Projects() ([]store.Project, error)
	Tasks(project string) ([]store.Task, error)
	KVPrefix(prefix string) ([][2]string, error)
	SessionProjects() (map[string]string, error)
	Sessions() ([]store.Session, error)
	Teams() ([]store.Team, error)
}

func (h *Hub) buildSnapshot(db snapStore) Snapshot {
	snap := Snapshot{Version: SnapshotVersion, Built: time.Now().UTC(),
		Projects: []agents.Project{}, Tasks: []agents.Task{}, Agents: []agents.Agent{}}
	src := h.sources()
	runs := h.workflowProgress()
	hidden := map[string]bool{}
	if ids, err := db.Hidden(); err == nil {
		for _, id := range ids {
			hidden[id] = true
		}
	}
	if ps, err := db.Projects(); err == nil {
		for _, p := range ps {
			snap.Projects = append(snap.Projects, agents.Project{ID: p.ID, Name: p.Name, Repo: p.Repo})
		}
	}
	projectOf, _ := db.SessionProjects()
	rows, _ := db.Sessions() // archived and deleted rows are not in it
	byTeam := map[string][]store.Session{}
	for _, x := range rows {
		if x.Team != "" {
			byTeam[x.Team] = append(byTeam[x.Team], x)
		}
	}
	seen := map[string]bool{}
	teams, _ := db.Teams()
	for _, t := range teams {
		if t.Status == statusMerged || hidden[t.Lead] {
			continue
		}
		info := store.TaskOf(t)
		task := agents.Task{ID: info.ID, Lead: t.Lead, Title: info.Title, Project: info.Project, Since: t.Updated}
		var members []agents.Agent
		for _, x := range byTeam[t.ID] {
			seen[x.ID] = true
			a := src.agentOf(x, task.ID, FirstNonEmpty(task.Project, projectOf[x.ID]))
			a.Doing = h.doing(x)
			members = append(members, a)
			snap.Agents = append(snap.Agents, a)
		}
		task.State = taskState(t, members)
		h.step(&task, runs, t.ID)
		snap.Tasks = append(snap.Tasks, task)
	}
	// Sessions in no team: solo conversations, the secretary, side threads.
	for _, x := range rows {
		if seen[x.ID] || x.Team != "" {
			continue
		}
		seen[x.ID] = true
		a := src.agentOf(x, "", projectOf[x.ID])
		a.Doing = h.doing(x)
		if x.Kind == store.KindAgent && x.Parent == "" {
			// a solo conversation is its own task (app/client/live.go:609)
			a.Task = x.ID
			in := signals(x, src.metas[x.ID], src.approvals[x.ID])
			task := agents.Task{ID: x.ID, Project: a.Project, Lead: x.ID, Title: FirstNonEmpty(x.Title, x.Name),
				Since: x.Updated, State: agents.TaskState([]agents.Agent{a}, false, agents.SoloDone(in))}
			h.step(&task, runs, "")
			snap.Tasks = append(snap.Tasks, task)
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
		x.Kind = storeKind(*meta)
		if x.Kind == store.KindSide {
			x.Parent = meta.SideOf
		}
		a := src.agentOf(x, "", "")
		a.Doing = h.doing(x)
		if a.Name == id && meta.Title == "" {
			a.Name = filepath.Base(meta.Dir)
		}
		snap.Agents = append(snap.Agents, a)
	}
	return snap
}

// storeKind is the store kind of a session by its grants row: a Bot's
// own kind, else an agent.
func storeKind(meta agentd.Meta) string {
	switch agentd.GrantsOf(meta).Kind {
	case agentd.GrantSide:
		return store.KindSide
	case agentd.RoleSecretary:
		return store.KindSecretary
	case agentd.RoleAdvisor:
		return store.KindAdvisor
	}
	return store.KindAgent
}
