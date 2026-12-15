package team

import (
	"context"
	"errors"
	"strings"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// spawn creates an agentd session and links it in the store before any
// of its events are imported; then queues its first prompt (so context
// set here is in place for it).
type SpawnRequest struct {
	Create   agentd.CreateRequest
	Row      store.Session // team, parent, role, name, origin, forked_from
	Prefix   string        // context sent before the first prompt
	Prompt   string        // first prompt ("" for none)
	CopyFrom string        // message whose chain becomes the session's history
	Strip    bool          // strip vendor-bound reasoning from that history
}

func (h *Hub) Spawn(ctx context.Context, r SpawnRequest) (store.Session, agentd.Meta, error) {
	h.hold.Lock()
	r.Create.Prompt = nil
	meta, err := h.m.Create(ctx, r.Create)
	if err != nil {
		h.hold.Unlock()
		return store.Session{}, meta, err
	}
	row, err := h.db.UpdateSession(meta.ID, func(x *store.Session) {
		fromMeta(x, meta)
		x.Team, x.Parent, x.Role, x.Name, x.Origin, x.ForkedFrom = r.Row.Team, r.Row.Parent, r.Row.Role, r.Row.Name, r.Row.Origin, r.Row.ForkedFrom
		x.NameSource, x.DelegatedBy, x.TaskText = r.Row.NameSource, r.Row.DelegatedBy, r.Row.TaskText
		if r.Row.Title != "" {
			x.Title = r.Row.Title
		}
		if x.Model == "" {
			x.Model = r.Create.Model
		}
	})
	if err == nil && r.CopyFrom != "" {
		if _, err = h.db.CopyChain(r.CopyFrom, meta.ID, r.Strip); err == nil {
			row, err = h.db.Session(meta.ID)
		}
	}
	if r.Prefix != "" {
		h.AddPrefix(meta.ID, r.Prefix)
	}
	h.hold.Unlock()
	if err != nil {
		return row, meta, err
	}
	h.TeamEvent(row.Team, "member", row)
	if r.Prompt != "" {
		if err := h.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Origin: agentd.OriginTeam, Text: r.Prompt}); err != nil {
			return row, meta, err
		}
	}
	return row, meta, nil
}

func FindAgent(list []agentd.Agent, id string) (agentd.Agent, bool) {
	for _, a := range list {
		if a.ID == id {
			return a, true
		}
	}
	return agentd.Agent{}, false
}

// spawnWorker starts a teammate for parent with task, in a worktree made
// from parent's current files.
func (h *Hub) spawnWorker(ctx context.Context, parent store.Session, team string, spec MemberSpec, nm workerName, role, task, origin string) (store.Session, agentd.Meta, error) {
	name := nm.Name
	set := h.Settings(team)
	// Worktrees go under the main repository, not inside the parent's.
	dir, wt, base := FirstNonEmpty(parent.Repo, parent.Dir), false, ""
	if spec.Device == "" && !remote(parent) {
		spec.Device = h.m.DefaultDevice(spec.Agent)
	}
	if !agentd.IsLocalNode(spec.Device) || remote(parent) {
		return h.spawnElsewhere(ctx, parent, team, spec, set, nm, role, task, origin)
	}
	// Every member gets its own worktree, a read-only one too: never the
	// main checkout. A failed creation fails the delegation (agentd).
	mode, work := h.teammateMode(parent, role, spec.Mode)
	if dir != "" && worktree.IsRepo(dir) {
		wt = true
		if cp, err := h.SnapshotNow(parent, "delegate to "+name); err == nil {
			base = cp.Commit
		}
	}
	if dir == "" {
		return store.Session{}, agentd.Meta{}, errors.New("the delegating session has no directory")
	}
	create := agentd.CreateRequest{Agent: spec.Agent, Dir: dir, Worktree: wt, Base: base, Model: spec.Model, Effort: spec.Effort, Node: "local",
		Mode: mode, WorkMode: work,
		Title: name + ": " + FirstLine(taskLine(task), 60)}
	set.route(&create)
	row, meta, err := h.Spawn(ctx, SpawnRequest{
		Create: create,
		Row: store.Session{Team: team, Parent: parent.ID, Role: role, Name: name, Origin: origin, NameSource: nm.Source,
			DelegatedBy: nm.By, TaskText: task},
		Prefix: spec.Brief,
	})
	if err != nil {
		return row, meta, err
	}
	return row, meta, h.firstPrompt(ctx, row, parent, team, task)
}

// firstPrompt gives a new teammate its task; with none (a draft launched
// without one: drafts.go) it waits idle, told who it works for with the
// first message it gets.
func (h *Hub) firstPrompt(ctx context.Context, x, parent store.Session, team, task string) error {
	if strings.TrimSpace(task) == "" {
		h.AddPrefix(x.ID, "[Paddock team] "+h.withAdvisorNote(team, idleWorkerNote(x, parent)))
		return nil
	}
	ref := h.GiveTask(FirstNonEmpty(x.DelegatedBy, parent.ID), x, task)
	return h.m.Prompt(ctx, x.ID, agentd.PromptRequest{Origin: agentd.OriginTeam, Text: h.withAdvisorNote(team, workerPrompt(x, parent, task, ref))})
}

// spawnElsewhere starts a teammate when it or its parent runs on another
// machine. The project's checkout there is spec.Dir, else the parent's
// repository path; files do not cross machines (work is delivered on git
// branches), so the worktree branches from that checkout's HEAD.
func (h *Hub) spawnElsewhere(ctx context.Context, parent store.Session, team string, spec MemberSpec, set Settings, nm workerName, role, task, origin string) (store.Session, agentd.Meta, error) {
	name := nm.Name
	// No device: the delegator's own machine. "local" is the Hub.
	node := spec.Device
	if node == "" && remote(parent) {
		node = parent.Device
	}
	if node == "auto" {
		picked, err := h.m.PickNode(node, spec.Agent)
		if err != nil {
			return store.Session{}, agentd.Meta{}, err
		}
		node = picked
	}
	if agentd.IsLocalNode(node) {
		node = "local" // explicit: not the agent's default device
	}
	dir := spec.Dir
	if dir == "" {
		// The project's checkout on that machine (cloned there if it has
		// none), else the delegator's own path when it is the same machine.
		if path, remoteURL, err := h.RepoOf(ctx, parent.ID); err == nil {
			if dir, err = h.CheckoutOn(ctx, DeviceOf(parent), path, remoteURL, node); err != nil {
				return store.Session{}, agentd.Meta{}, err
			}
		} else if NormDevice(node) == DeviceOf(parent) {
			dir = FirstNonEmpty(parent.Repo, parent.Dir)
		}
	}
	if dir == "" {
		return store.Session{}, agentd.Meta{}, errors.New("give the project's directory on that device (dir)")
	}
	mode, work := h.teammateMode(parent, role, spec.Mode)
	create := agentd.CreateRequest{Agent: spec.Agent, Dir: dir, Worktree: true, Model: spec.Model, Effort: spec.Effort, Node: node,
		Mode: mode, WorkMode: work,
		Title: name + ": " + FirstLine(taskLine(task), 60)}
	set.route(&create) // the node is told the way, not left to its own defaults
	row := store.Session{Team: team, Parent: parent.ID, Role: role, Name: name, Origin: origin, NameSource: nm.Source,
		DelegatedBy: nm.By, TaskText: task}
	x, meta, err := h.Spawn(ctx, SpawnRequest{Create: create, Row: row, Prefix: spec.Brief})
	if err != nil && strings.Contains(err.Error(), "not in a git repository") {
		create.Worktree = false
		x, meta, err = h.Spawn(ctx, SpawnRequest{Create: create, Row: row, Prefix: spec.Brief})
	}
	if err != nil {
		return x, meta, err
	}
	return x, meta, h.firstPrompt(ctx, x, parent, team, task)
}

// SnapshotNow checkpoints a session's working tree now, on the machine that
// runs it (announced like the checkpoints agentd takes before turns).
func (h *Hub) SnapshotNow(x store.Session, msg string) (worktree.Checkpoint, error) {
	res, err := h.m.Snapshot(context.Background(), x.ID, msg)
	return res.Checkpoint, err
}

// InRepo reports whether a session works in a git repository, on the
// machine that runs it.
func (h *Hub) InRepo(id string, meta agentd.Meta) bool {
	if meta.Node == "" {
		return worktree.IsRepo(meta.Dir)
	}
	g, err := h.m.Git(context.Background(), id)
	return err == nil && g.Repo
}
