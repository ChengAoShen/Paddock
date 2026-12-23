package client

import "paddock/internal/agents"

// The one boundary between the workspace and internal/agents (B3). Every
// agent's State, Waiting and Background and every task's State come from
// the Hub's snapshot (internal/team/snapshot.go); the App works none of
// them out. A Hub older than the snapshot and the sample workspace, which
// plays a Hub, are the exception, in oldhub.go (DeriveStates). A row the
// snapshot does not have yet (one started between two reads) has no State
// until the next read: its dot shows its program's Status meanwhile
// (Agent.Shown). Agent.Status stays the program's status, for what acts
// on the program (stop, resume, the composer).

// applyStates fills the workspace's states and counts from snap, the
// Hub's snapshot; derive: the Hub has none (older than 0.0.20).
func applyStates(w *Workspace, snap *Snapshot, derive bool) {
	if snap == nil {
		if derive {
			DeriveStates(w)
		} else {
			w.Counts = CountsOf(w.Agents)
		}
		return
	}
	snapAgents, snapTasks, byLead := map[string]agents.Agent{}, map[string]agents.Task{}, map[string]agents.Task{}
	for _, a := range snap.Agents {
		snapAgents[a.ID] = a
	}
	for _, t := range snap.Tasks {
		snapTasks[t.ID] = t
		if t.Lead != "" {
			byLead[t.Lead] = t
		}
	}
	// A team's Task carries the team id; the snapshot names it by its
	// store task (snapID). Else by id (a solo conversation), else by lead,
	// which both sides carry.
	snapTask := func(t Task) (agents.Task, bool) {
		for _, id := range []string{t.snapID, t.ID} {
			if x, ok := snapTasks[id]; ok && id != "" {
				return x, true
			}
		}
		x, ok := byLead[t.Lead]
		return x, ok && t.Lead != ""
	}
	fill := func(a *Agent) {
		if x, ok := snapAgents[a.ID]; ok {
			a.State, a.Waiting = x.State, x.Waiting
			a.Background = x.State == agents.Idle && x.Background > 0
		}
	}
	for i := range w.Agents {
		fill(&w.Agents[i])
	}
	for i := range w.EndedSubs {
		fill(&w.EndedSubs[i])
	}
	for i := range w.Tasks {
		t := &w.Tasks[i]
		if x, ok := snapTask(*t); ok {
			t.State = x.State
		}
		t.Status, t.Progress = statusOf(t.State), progressOf(t.State)
	}
	w.Counts = CountsOf(w.Agents)
}

// CountsOf are agents.Count over a list of the workspace's agents (filled
// by applyStates): members by state, items waiting.
func CountsOf(as []Agent) Counts {
	out := make([]agents.Agent, 0, len(as))
	for _, a := range as {
		if a.Planned || a.Draft || a.BgTask != "" {
			continue
		}
		out = append(out, asAgent(a))
	}
	return agents.Count(out)
}

// asAgent places a workspace agent among agents' roles (矛盾清单, 角色对照).
func asAgent(a Agent) agents.Agent {
	role := agents.RoleWorker
	switch {
	case a.Role.IsBot():
		role = agents.RoleResident
	case a.Role == RoleLead:
		role = agents.RoleLead
	case a.Role == RoleReviewer:
		role = agents.RoleReviewer
	case a.Role == RoleSubagent:
		role = agents.RoleHelper
	case a.Role == RoleHistory:
		role = agents.RoleHistory
	}
	bg := 0
	if a.Background {
		bg = 1
	}
	return agents.Agent{ID: a.ID, Task: a.TaskID, Parent: a.ParentID, Role: role, State: a.State, Waiting: a.Waiting, Background: bg}
}

// statusOf is a task's State in the pages' older word (Task.Status).
func statusOf(s State) Status {
	switch s {
	case agents.NeedsYou:
		return StatusWaiting
	case "":
		return StatusIdle
	}
	return Status(s)
}

// progressOf: done 1, busy or needing you ½ (迁移表).
func progressOf(s State) float64 {
	switch {
	case s == agents.Done:
		return 1
	case agents.Busy(s) || s == agents.NeedsYou:
		return 0.5
	}
	return 0
}

// Active: busy or needing you (home's active(), without "stuck").
func Active(s State) bool { return agents.Busy(s) || s == agents.NeedsYou }

// Busy: a turn is going (starting or running).
func Busy(s State) bool { return agents.Busy(s) }

// Working: busy, or idle with background tasks (the board's in progress).
func Working(a Agent) bool {
	return agents.Working(a.State, map[bool]int{true: 1}[a.Background])
}

// Shown is the agent's state in the pages' status words, for its dot and
// the most urgent state of a folded row: needs-you when it has items
// waiting. Its Status before states are filled (a placeholder).
func (a Agent) Shown() Status {
	switch {
	case a.Asleep && a.Waiting == 0:
		// Resting, its program stopped: idle, or done once it reported.
		if a.ReportStatus == "done" {
			return StatusDone
		}
		return StatusIdle
	case a.State == "", a.Status == StatusQueued:
		return a.Status
	case a.State == agents.Idle && a.Status == StatusDone:
		return StatusDone // the same quiet dot, its own word
	case a.Waiting > 0:
		return StatusWaiting
	}
	return statusOf(a.State)
}
