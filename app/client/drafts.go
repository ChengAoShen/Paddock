package client

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Draft agents (internal/team drafts.go): agents the person set up on the
// board's Graph and has not launched. The Hub keeps them, so every device
// shows them; they have no process and spend no quota. On the Graph each
// is a dashed card (DraftAgents), as a planned teammate is; Launch starts
// them (SessionAPI).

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
		p := FindDraft(w, d.Parent)
		if p == nil {
			return d
		}
		d = *p
	}
	return d
}

func FindDraft(w *Workspace, id string) *Draft {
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
	d := FindDraft(w, id)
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
	if p := AgentByID(w, r.Parent); p != nil {
		return p.TaskID
	}
	return draftTaskPrefix + r.ID
}

func AgentByID(w *Workspace, id string) *Agent {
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
		case d.Parent == "" || d.Role == DraftLead && FindDraft(w, d.Parent) == nil && AgentByID(w, d.Parent) == nil:
			role = RoleLead
		}
		p := prog[d.Program]
		name := nonEmpty(d.Name, nonEmpty(p.Name, KnownProgramName(d.Program), d.Program))
		icon := nonEmpty(p.Icon, IconFor(d.Program))
		device := d.Device
		if device == "" {
			if a := AgentByID(w, d.Parent); a != nil {
				device = a.Device
			}
		}
		activity := NotLaunchedYet
		if d.Duty != "" {
			activity = d.Duty
		}
		out = append(out, Agent{ID: d.ID, TaskID: task, ParentID: d.Parent, Name: name, NameSource: "user", Role: role,
			Program: d.Program, ProgramName: nonEmpty(p.Name, KnownProgramName(d.Program), d.Program), Icon: icon,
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
		out = append(out, Task{ID: draftTaskPrefix + d.ID, ProjectID: DraftProject(w, d), Title: nonEmpty(d.Name, d.Task),
			Status: StatusQueued, Lead: d.ID, Created: d.Created, Updated: d.Updated})
	}
	return out
}

// DraftProject is the project of a draft's folder: one the workspace has
// (by its path), else one of its own ("p:" and the folder's repository).
func DraftProject(w *Workspace, d Draft) string {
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
