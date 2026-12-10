package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Draft agents (internal/team drafts.go): agents the person set up on the
// board's Graph and has not launched. The Hub keeps them, so every device
// shows them; they have no process and spend no quota. On the Graph each
// is a dashed card (DraftAgents), as a planned teammate is; Launch starts
// them (DraftOps).

// Draft roles and reclaim policies (internal/team's).
const (
	DraftLead     = "lead"
	DraftWorker   = "worker"
	DraftReviewer = "reviewer"
	DraftAdvisor  = "advisor"

	ReclaimDone = "done" // sleeps once it reports done
	ReclaimIdle = "idle" // sleeps after the idle time (the default)
	ReclaimKeep = "keep" // never put to sleep by Paddock
)

// Draft is an agent set up and not launched (internal/store.Draft).
type Draft struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Program string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Device  string `json:"device,omitempty"`
	// Dir is its project or folder; Repo that folder's repository (the
	// Hub's, for the project region it shows in).
	Dir  string `json:"dir,omitempty"`
	Repo string `json:"repo,omitempty"`
	// Duty is what it is there for, in a sentence or two.
	Duty string `json:"duty,omitempty"`
	Mode string `json:"mode,omitempty"`
	// What it may do.
	MayDelegate bool `json:"may_delegate,omitempty"`
	MayMerge    bool `json:"may_merge,omitempty"`
	ReadOnly    bool `json:"read_only,omitempty"`
	// Task is its first task (optional).
	Task string `json:"task,omitempty"`
	// Parent is the agent (or draft) it works under; Team the running
	// team it joins (set by the Hub from its parent).
	Parent string `json:"parent,omitempty"`
	Team   string `json:"team,omitempty"`
	// Role: DraftLead, DraftWorker, DraftReviewer, DraftAdvisor ("": a
	// worker under a parent, a lead under none).
	Role string `json:"role,omitempty"`
	// Reclaim: ReclaimDone, ReclaimIdle ("" is it) or ReclaimKeep.
	Reclaim string    `json:"reclaim,omitempty"`
	Created time.Time `json:"created,omitzero"`
	Updated time.Time `json:"updated,omitzero"`
}

// DraftOps are a source's draft agents.
type DraftOps interface {
	// PutDraft makes a draft (no ID) or changes one; it returns it as
	// the Hub keeps it.
	PutDraft(ctx context.Context, d Draft) (Draft, error)
	// DeleteDraft removes one; the drafts under it move under its parent.
	DeleteDraft(ctx context.Context, id string) error
	// LaunchDrafts starts drafts, and the drafts they are under first.
	LaunchDrafts(ctx context.Context, ids []string) error
}

// DraftTask is the id of the tree a draft under no running agent starts:
// its top draft's.
const draftTaskPrefix = "draft:"

// IsDraftTask says whether a task id is a tree of drafts only.
func IsDraftTask(id string) bool { return strings.HasPrefix(id, draftTaskPrefix) }

// DraftOf is the draft an agent of DraftAgents stands for.
func DraftOf(w *Workspace, a Agent) *Draft {
	if w == nil || !a.Draft {
		return nil
	}
	for i := range w.Drafts {
		if w.Drafts[i].ID == a.ID {
			return &w.Drafts[i]
		}
	}
	return nil
}

// DraftRoot is the top draft of the drafts above d (d itself when it is
// under an agent or none).
func DraftRoot(w *Workspace, d Draft) Draft {
	for range 64 {
		p := findDraft(w, d.Parent)
		if p == nil {
			return d
		}
		d = *p
	}
	return d
}

func findDraft(w *Workspace, id string) *Draft {
	if id == "" {
		return nil
	}
	for i := range w.Drafts {
		if w.Drafts[i].ID == id {
			return &w.Drafts[i]
		}
	}
	return nil
}

// DraftTree is the drafts of the tree a draft is in (under the same top
// draft, or of the same running team), launched together.
func DraftTree(w *Workspace, id string) []string {
	d := findDraft(w, id)
	if d == nil {
		return nil
	}
	key := draftTreeKey(w, *d)
	var out []string
	for _, x := range w.Drafts {
		if draftTreeKey(w, x) == key {
			out = append(out, x.ID)
		}
	}
	return out
}

func draftTreeKey(w *Workspace, d Draft) string {
	r := DraftRoot(w, d)
	if p := agentIn(w, r.Parent); p != nil {
		return p.TaskID
	}
	return draftTaskPrefix + r.ID
}

func agentIn(w *Workspace, id string) *Agent {
	if id == "" {
		return nil
	}
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			return &w.Agents[i]
		}
	}
	return nil
}

// DraftsOfTask are the drafts that show in a task's tree.
func DraftsOfTask(w *Workspace, taskID string) []string {
	var out []string
	for _, x := range w.Drafts {
		if draftTreeKey(w, x) == taskID {
			out = append(out, x.ID)
		}
	}
	return out
}

// DraftAgents are the drafts as placeholder agents (Draft set, no
// session) for the views that draw trees: under their parent, in its
// task; a tree of drafts alone is a task of its own (DraftTasks).
func DraftAgents(w *Workspace) []Agent {
	if w == nil || len(w.Drafts) == 0 {
		return nil
	}
	prog := map[string]Program{}
	for _, p := range w.Programs {
		prog[p.ID] = p
	}
	out := make([]Agent, 0, len(w.Drafts))
	for _, d := range w.Drafts {
		task := draftTreeKey(w, d)
		role := RoleWorker
		switch {
		case d.Role == DraftAdvisor:
			role = RoleAdvisor
		case d.Role == DraftReviewer:
			role = RoleReviewer
		case d.Parent == "" || d.Role == DraftLead && findDraft(w, d.Parent) == nil && agentIn(w, d.Parent) == nil:
			role = RoleLead
		}
		p := prog[d.Program]
		name := nonEmpty(d.Name, nonEmpty(p.Name, mockProgramName(d.Program), d.Program))
		icon := nonEmpty(p.Icon, IconFor(d.Program))
		device := d.Device
		if device == "" {
			if a := agentIn(w, d.Parent); a != nil {
				device = a.Device
			}
		}
		activity := NotLaunchedYet
		if d.Duty != "" {
			activity = d.Duty
		}
		out = append(out, Agent{ID: d.ID, TaskID: task, ParentID: d.Parent, Name: name, NameSource: "user", Role: role,
			Program: d.Program, ProgramName: nonEmpty(p.Name, mockProgramName(d.Program), d.Program), Icon: icon,
			Model: d.Model, ModelIcon: IconFor(d.Model), Effort: d.Effort, Mode: d.Mode, Device: device, Dir: d.Dir,
			Status: StatusQueued, Activity: activity, TaskDesc: d.Task, Draft: true, Started: d.Created, Updated: d.Updated})
	}
	return out
}

// NotLaunchedYet is a draft's note.
const NotLaunchedYet = "Draft: not launched yet"

// DraftTasks are the trees of drafts alone as tasks, in the project of
// their top draft's folder (DraftProjects adds the projects none has).
func DraftTasks(w *Workspace) []Task {
	if w == nil {
		return nil
	}
	var out []Task
	for _, d := range w.Drafts {
		if d.Parent != "" {
			continue
		}
		out = append(out, Task{ID: draftTaskPrefix + d.ID, ProjectID: draftProject(w, d), Title: nonEmpty(d.Name, d.Task),
			Status: StatusQueued, Lead: d.ID, Created: d.Created, Updated: d.Updated})
	}
	return out
}

// draftProject is the project of a draft's folder: one the workspace has
// (by its path), else one of its own ("p:" and the folder's repository).
func draftProject(w *Workspace, d Draft) string {
	dir := nonEmpty(d.Repo, d.Dir)
	if dir == "" {
		return ""
	}
	for _, p := range w.Projects {
		if p.Path != "" && (p.Path == dir || strings.HasPrefix(filepath.Clean(dir)+"/", filepath.Clean(p.Path)+"/")) {
			return p.ID
		}
	}
	return "p:" + dir
}

// DraftProjects are the projects the trees of drafts are in that the
// workspace does not list.
func DraftProjects(w *Workspace) []Project {
	if w == nil {
		return nil
	}
	var out []Project
	for _, t := range DraftTasks(w) {
		if t.ProjectID == "" || slices.ContainsFunc(w.Projects, func(p Project) bool { return p.ID == t.ProjectID }) ||
			slices.ContainsFunc(out, func(p Project) bool { return p.ID == t.ProjectID }) {
			continue
		}
		path := strings.TrimPrefix(t.ProjectID, "p:")
		out = append(out, Project{ID: t.ProjectID, Name: filepath.Base(path), Path: path})
	}
	return out
}

// ── Live ────────────────────────────────────────────────────

var _ DraftOps = (*Live)(nil)

// drafts reads the Hub's drafts (none from a Hub without them).
func (a *Agentd) drafts(ctx context.Context) []Draft {
	var out []Draft
	if err := a.doNew(ctx, http.MethodGet, "/v1/drafts", nil, &out); err != nil {
		return nil
	}
	return out
}

func (l *Live) PutDraft(ctx context.Context, d Draft) (Draft, error) {
	d.Device = l.nodeName(d.Device)
	var out Draft
	var err error
	if d.ID == "" {
		err = l.agentd.doNew(ctx, http.MethodPost, "/v1/drafts", d, &out)
	} else {
		err = l.agentd.doNew(ctx, http.MethodPut, "/v1/drafts/"+url.PathEscape(d.ID), d, &out)
	}
	l.notify(Change{Kind: "workspace"})
	return out, err
}

func (l *Live) DeleteDraft(ctx context.Context, id string) error {
	err := l.agentd.doNew(ctx, http.MethodDelete, "/v1/drafts/"+url.PathEscape(id), nil, nil)
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) LaunchDrafts(ctx context.Context, ids []string) error {
	var out struct {
		Errors []string `json:"errors"`
	}
	err := l.agentd.doNew(ctx, http.MethodPost, "/v1/drafts/launch", map[string]any{"ids": ids, "lang": Lang()}, &out)
	l.notify(Change{Kind: "workspace"})
	l.wake()
	if err == nil && len(out.Errors) > 0 {
		err = errors.New(strings.Join(out.Errors, "; "))
	}
	return err
}

// ── Mock ────────────────────────────────────────────────────

var _ DraftOps = (*Mock)(nil)

func (m *Mock) PutDraft(ctx context.Context, d Draft) (Draft, error) {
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
		for p, i := findDraft(&m.st.ws, d.Parent), 0; p != nil && i < 64; i++ {
			if p.ID == d.ID {
				return d, errors.New("a draft cannot be under one of the drafts under it")
			}
			p = findDraft(&m.st.ws, p.Parent)
		}
		if a := agentIn(&m.st.ws, d.Parent); a != nil {
			d.Team = a.TaskID
		} else if p := findDraft(&m.st.ws, d.Parent); p != nil {
			d.Team = p.Team
		} else {
			return d, errors.New("no agent or draft " + d.Parent + " to put it under")
		}
	} else {
		d.Team = ""
		if d.Role == DraftAdvisor || d.Role == DraftReviewer {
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
		for findDraft(&m.st.ws, d.ID) != nil {
			n++
			d.ID = "d-" + strconv.Itoa(n)
		}
		d.Created = now
		m.st.ws.Drafts = append(m.st.ws.Drafts, d)
	} else {
		cur := findDraft(&m.st.ws, d.ID)
		if cur == nil {
			return d, errors.New("no draft " + d.ID)
		}
		d.Created = cur.Created
		*cur = d
	}
	m.notify(Change{Kind: "workspace"})
	return d, nil
}

func (m *Mock) DeleteDraft(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := findDraft(&m.st.ws, id)
	if d == nil {
		return errors.New("no draft " + id)
	}
	gone := *d
	for i := range m.st.ws.Drafts {
		if x := &m.st.ws.Drafts[i]; x.Parent == id {
			x.Parent, x.Team = gone.Parent, gone.Team
			if x.Parent == "" && (x.Role == DraftAdvisor || x.Role == DraftReviewer) {
				x.Role = ""
			}
		}
	}
	m.st.ws.Drafts = slices.DeleteFunc(m.st.ws.Drafts, func(x Draft) bool { return x.ID == id })
	m.notify(Change{Kind: "workspace"})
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
		for d, i := findDraft(&m.st.ws, id), 0; d != nil && i < 64; i++ {
			want[d.ID] = true
			d = findDraft(&m.st.ws, d.Parent)
		}
	}
	if len(want) == 0 {
		return errors.New("no drafts to launch")
	}
	depth := func(d Draft) int {
		n := 0
		for p := findDraft(&m.st.ws, d.Parent); p != nil && n < 64; p = findDraft(&m.st.ws, p.Parent) {
			n++
		}
		return n
	}
	var order []Draft
	for _, d := range m.st.ws.Drafts {
		if want[d.ID] {
			order = append(order, d)
		}
	}
	slices.SortStableFunc(order, func(a, b Draft) int { return depth(a) - depth(b) })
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
		a := Agent{ID: aid, Name: nonEmpty(d.Name, mockProgramName(prog), prog), NameSource: "user", DelegatedBy: "you", Program: prog,
			ProgramName: nonEmpty(mockProgramName(prog), prog), Icon: IconFor(prog), Model: d.Model, ModelIcon: IconFor(d.Model),
			Device: nonEmpty(d.Device, "Studio Mac"), Effort: d.Effort, Mode: d.Mode, Status: StatusIdle, TaskDesc: d.Task, Started: now, Updated: now}
		if prog == "claude" {
			a.Icon = "claudecode"
		}
		var t *Task
		if parent == "" {
			proj := draftProject(&m.st.ws, d)
			if !slices.ContainsFunc(m.st.ws.Projects, func(p Project) bool { return p.ID == proj }) {
				path := strings.TrimPrefix(proj, "p:")
				m.st.ws.Projects = append(m.st.ws.Projects, Project{ID: proj, Name: filepath.Base(path), Path: path})
			}
			m.st.ws.Tasks = append(m.st.ws.Tasks, Task{ID: "t-" + d.ID, ProjectID: proj, Title: nonEmpty(d.Name, d.Task, "Draft team"),
				Status: StatusIdle, Template: "solo", Lead: aid, Created: now, Updated: now})
			t = &m.st.ws.Tasks[len(m.st.ws.Tasks)-1]
			a.Role = RoleLead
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
			a.Role = RoleWorker
			if d.Role == DraftAdvisor {
				a.Role = RoleAdvisor
				t.Advisor = &TaskAdvisor{Session: aid, Program: prog, Model: d.Model, Status: StatusIdle, ReviewDone: true, Cap: 5, Rounds: 2}
			}
			if d.Role == DraftReviewer {
				t.Reviews = append(t.Reviews, ReviewRule{Of: p.ID, By: aid, Rounds: DefaultReviewRounds})
			}
		}
		a.TaskID, a.Branch = t.ID, t.Branch
		m.st.ws.Agents = append(m.st.ws.Agents, a)
		sd := &SessionDetail{Agent: a, Task: *t, Models: []ModelOption{{Value: a.Model, Name: a.Model}}}
		m.st.sessions[aid] = sd
		if d.Task != "" {
			m.startTurnLocked(aid, sd, PromptInput{Text: d.Task})
		}
		became[d.ID] = aid
		for i := range m.st.ws.Drafts {
			if x := &m.st.ws.Drafts[i]; x.Parent == d.ID {
				x.Parent, x.Team = aid, t.ID
			}
		}
		m.st.ws.Drafts = slices.DeleteFunc(m.st.ws.Drafts, func(x Draft) bool { return x.ID == d.ID })
	}
	m.notify(Change{Kind: "workspace"})
	return nil
}
