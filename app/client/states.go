package client

import "paddock/internal/agents"

// The one boundary between the workspace and internal/agents (B3). Every
// agent's State, Waiting and Background and every task's State come from
// the Hub's snapshot when the agent or task is in it; else (a Hub older
// than /v1/snapshot, the mock, a row the snapshot does not have yet: a
// queued agent, one started between two reads) from the same
// internal/agents functions over the workspace's own fields. Nothing else
// in the App derives a state; Agent.Status stays the program's status, for
// what acts on the program (stop, resume, the composer).

// applyStates fills the workspace's states and counts.
func applyStates(w *Workspace) {
	pending := map[string]int{}
	for _, p := range w.Approvals {
		pending[p.SessionID]++
	}
	snapAgents, snapTasks, byLead := map[string]agents.Agent{}, map[string]agents.Task{}, map[string]agents.Task{}
	if s := w.Snapshot; s != nil {
		for _, a := range s.Agents {
			snapAgents[a.ID] = a
		}
		for _, t := range s.Tasks {
			snapTasks[t.ID] = t
			if t.Lead != "" {
				byLead[t.Lead] = t
			}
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
			return
		}
		derive(a, pending[a.ID])
	}
	for i := range w.Agents {
		fill(&w.Agents[i])
	}
	for i := range w.EndedSubs {
		fill(&w.EndedSubs[i])
	}
	byTask := map[string][]agents.Agent{}
	for _, a := range w.Agents {
		if a.Planned || a.Draft || a.BgTask != "" {
			continue // as CountsOf and TaskStateOf
		}
		byTask[a.TaskID] = append(byTask[a.TaskID], asAgent(a))
	}
	for i := range w.Tasks {
		t := &w.Tasks[i]
		if x, ok := snapTask(*t); ok {
			t.State = x.State
		} else {
			t.State = agents.TaskState(byTask[t.ID], !t.Accepted.IsZero(), taskDone(w, *t))
		}
		t.Status, t.Progress = statusOf(t.State), progressOf(t.State)
	}
	w.Counts = CountsOf(w.Agents)
}

// derive fills an agent's State, Waiting and Background from its own
// fields with internal/agents (no snapshot row for it).
func derive(a *Agent, approvals int) {
	in := signalsOf(*a, approvals)
	a.State, a.Waiting = agents.StateOf(in), agents.ItemsOf(in)
	a.Background = a.State == agents.Idle && agents.BackgroundOf(in) > 0
}

// TaskStateOf is a task's State: the one filled in (the snapshot's, or
// applyStates'), else derived the same way from a workspace whose states
// were never filled (a page's own sample).
func TaskStateOf(w *Workspace, t Task) State {
	if t.State != "" {
		return t.State
	}
	pending := map[string]int{}
	for _, p := range w.Approvals {
		pending[p.SessionID]++
	}
	var as []agents.Agent
	for _, a := range w.Agents {
		if a.TaskID != t.ID || a.Planned || a.Draft || a.BgTask != "" {
			continue
		}
		if a.State == "" {
			derive(&a, pending[a.ID])
		}
		as = append(as, asAgent(a))
	}
	return agents.TaskState(as, !t.Accepted.IsZero(), taskDone(w, t))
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

// taskDone is TaskState's done for a task the snapshot lacks: its team's
// status is done (the Hub's rule), or its lead reported done; a solo conversation idle after a turn (agents.SoloDone).
func taskDone(w *Workspace, t Task) bool {
	if t.teamDone {
		return true // the team's status, as the Hub reads it
	}
	for _, a := range w.Agents {
		if a.ID != t.Lead {
			continue
		}
		if t.Template == "solo" && a.TaskID == a.ID {
			return agents.SoloDone(signalsOf(a, 0))
		}
		return a.ReportStatus == agents.ReportDone
	}
	return false
}

// signalsOf is what agents.StateOf reads, from an agent's own fields.
func signalsOf(a Agent, approvals int) agents.Signals {
	raw := string(a.Status)
	if a.Status == StatusQueued {
		raw = agents.ProcStarting // about to start: busy, as starting is
	}
	in := agents.Signals{Process: raw, Approvals: approvals, Report: a.ReportStatus,
		HandedOff: a.Role == RoleHistory || a.HandedTo != "", Turns: a.Turns}
	switch {
	case a.Role == RoleSubagent:
		in.Sub, in.SubStatus = true, raw // by its tool result or task state
	case a.Status == StatusDone:
		// no program status: a member whose turn is over (the mock's
		// word). Its program still runs, as an idle one's does.
		in.Process = agents.ProcIdle
	}
	if a.Outage != nil {
		in.Outage, in.OutageRunning = true, a.Outage.Running
	}
	if a.Background {
		in.Background = 1
	}
	return in
}

// asAgent places a workspace agent among agents' roles (矛盾清单, 角色对照).
func asAgent(a Agent) agents.Agent {
	role := agents.RoleWorker
	switch a.Role {
	case RoleLead:
		role = agents.RoleLead
	case RoleReviewer:
		role = agents.RoleReviewer
	case RoleSubagent:
		role = agents.RoleHelper
	case RoleAdvisor, RoleSecretary:
		role = agents.RoleResident
	case RoleHistory:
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
	case a.State == "", a.Status == StatusQueued:
		return a.Status
	case a.State == agents.Idle && a.Status == StatusDone:
		return StatusDone // the same quiet dot, its own word
	case a.Waiting > 0:
		return StatusWaiting
	}
	return statusOf(a.State)
}
