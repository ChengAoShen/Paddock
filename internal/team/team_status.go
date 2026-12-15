package team

import (
	"errors"
	"fmt"
	"time"

	"paddock/internal/agents"
	"paddock/internal/store"
)

// TeamStatus is a team as the board shows it.
type TeamStatus struct {
	store.Team
	TaskInfo     *store.Task   `json:"task_info,omitempty"`
	State        string        `json:"state"` // working, waiting, attention, done, idle
	Members      []MemberState `json:"members"`
	Messages     int           `json:"messages"`
	UnreadForYou int           `json:"unread_for_you"`
	Deliverables int           `json:"deliverables"`
	Approvals    int           `json:"approvals"`
	// Machines are the Hub and the machines the members run on.
	Machines []Machine `json:"machines"`
	// Advisor is the team's advisor, when it has one: its conversation is
	// among Members too (role "advisor"), never counted as a teammate.
	Advisor *AdvisorStatus `json:"advisor,omitempty"`
	// Reviews are its review rules (advising.go, internal/team/advisor).
	Reviews []ReviewRule `json:"reviews,omitempty"`
	// Accepted is when the person accepted the finished task (accept.go);
	// absent while it is not.
	Accepted *time.Time `json:"accepted,omitempty"`
}

// MemberState is one member on the board.
type MemberState struct {
	store.Session
	Live      string      `json:"live_status"`
	Approvals int         `json:"approvals,omitempty"`
	Usage     store.Usage `json:"usage"`
	Subagents int         `json:"subagents,omitempty"`
	// Machine is the machine the member runs on ("local" is the Hub) and
	// Offline is set while that machine is disconnected.
	Machine string `json:"machine"`
	Offline bool   `json:"offline,omitempty"`
	// StopReason is "idle" when Paddock stopped it after it was idle a
	// while (reclaim.go): finished and asleep, not broken.
	StopReason string `json:"stop_reason,omitempty"`
	// Merge is what auto-merge did with its branch (automerge.go).
	Merge *MergeRecord `json:"merge,omitempty"`
	// Step is the title of its latest tool call (what it is doing now,
	// in the program's words; never its prompt), "" before any.
	Step string `json:"step,omitempty"`
}

// TeamStatus describes a team for the board.
func (h *Hub) TeamStatus(id string) (TeamStatus, error) {
	h.MigrateReviews(id)
	t, err := h.db.Team(id)
	if err != nil {
		return TeamStatus{}, fmt.Errorf("no team %s", id)
	}
	ts := TeamStatus{Team: t, Members: []MemberState{}, Reviews: h.ReviewRules(id)}
	task := store.TaskOf(t)
	ts.TaskInfo = &task
	src := h.sources()
	all, _ := h.db.TeamSessions(id)
	subs := map[string]int{}
	for _, x := range all {
		if x.Kind == store.KindSubagent {
			subs[x.Parent]++
		}
	}
	adv, hasAdv := h.AdvisorOf(id)
	if hasAdv {
		ts.Advisor = h.advisorStatus(id, adv)
	}
	var counted []agents.Agent // the team's state is derived from these
	waiting := false
	for _, x := range all {
		meta := src.metas[x.ID]
		if x.Kind == store.KindAdvisor && hasAdv && x.ID == adv.Session {
			// Shown with the team, never counted as a teammate at work.
			x.Status = shownStatus(x, meta)
			ms := MemberState{Session: x, Live: ts.Advisor.Status, Usage: h.db.GetUsage(x.ID), Machine: DeviceOf(x)}
			if meta != nil {
				ms.Offline = meta.Offline
			}
			ts.Members = append(ts.Members, ms)
			continue
		}
		if x.Kind != store.KindAgent {
			continue
		}
		live := process(x, meta)
		x.Status = shownStatus(x, meta)
		ms := MemberState{Session: x, Live: live, Approvals: src.approvals[x.ID], Usage: h.db.GetUsage(x.ID), Subagents: subs[x.ID],
			Machine: DeviceOf(x)}
		if meta != nil {
			ms.Offline, ms.StopReason = meta.Offline, meta.StopReason
		}
		ms.Merge = h.MergeRecordOf(x.ID)
		ms.Step = h.stepOf(x.ID)
		a := src.agentOf(x, t.TaskID(), "")
		ms.Approvals = src.approvals[x.ID]
		if a.Waiting == 0 {
			ms.Approvals = 0
			if ms.Live == agents.ProcWaiting && src.delegated[x.ID] > 0 {
				ms.Live = agents.ProcRunning
			}
		}
		ts.Members = append(ts.Members, ms)
		ts.Approvals += ms.Approvals
		if x.Status == agents.ProcHandedOff {
			continue
		}
		counted = append(counted, a)
		if a.Waiting > 0 {
			waiting = true
		}
	}
	if at := t.Accepted; !at.IsZero() {
		ts.Accepted = &at
	}
	ts.State = teamState(t, counted, waiting)
	if msgs, err := h.db.TeamMessages(id, 0); err == nil {
		ts.Messages = len(msgs)
	}
	if in, err := h.db.Inbox(store.ToHuman, true); err == nil {
		for _, m := range in {
			if m.Team == id && ForPerson(m) {
				ts.UnreadForYou++
			}
		}
	}
	if ds, err := h.db.Deliverables(id, ""); err == nil {
		ts.Deliverables = len(WithoutWorkingFiles(ds))
	}
	ts.Machines = h.machines(ts.Members)
	return ts, nil
}

// teamState is TeamStatus.State, in the words the board has always read
// (working, waiting, attention, done, idle), from agents.TaskState over
// the team's members (not sub-agents: 矛盾 19; not the advisor, not
// handed-off members). done: the lead reported done. Acceptance also counts as done.
// waiting: some member has an approval pending or its program waits
// ("waiting"); a member needing you for a blocked or failed report is
// "attention".
// taskState is a task's state: computed (agents.TaskState) from its
// agents, its lead's done report (store.TeamDone) and the person's
// acceptance, all on its record; never stored.
func taskState(t store.Team, members []agents.Agent) agents.State {
	return agents.TaskState(members, !t.Accepted.IsZero(), t.Status == store.TeamDone)
}

// teamState is taskState in the words of a team's status on the wire.
func teamState(t store.Team, members []agents.Agent, waiting bool) string {
	switch taskState(t, members) {
	case agents.NeedsYou:
		if waiting {
			return "waiting"
		}
		return "attention"
	case agents.Error:
		return "attention"
	case agents.Running, agents.Starting:
		return "working"
	case agents.Done:
		return "done"
	}
	return "idle"
}

// Node is one node of a team or session tree (the view lives in
// internal/agents; /v1/team keeps its JSON).
type Node = agents.TreeNode

func (h *Hub) node(x store.Session) *Node {
	edge := ""
	if x.Origin == "split" {
		edge = "split"
	}
	n := &Node{Edge: edge, Session: x.ID, Kind: x.Kind, Role: x.Role, Name: x.Name, NameSource: x.NameSource, DelegatedBy: x.DelegatedBy,
		Task: x.TaskText, Agent: x.Agent, Model: x.Model, Status: x.Status,
		Title: x.Title, Branch: x.Branch, Origin: x.Origin, Report: x.ReportStatus, Summary: x.ReportSummary, Children: []*Node{}}
	meta := h.Meta(x.ID)
	n.Status = process(x, meta)
	if meta != nil && x.Kind == store.KindAgent {
		n.StopReason = meta.StopReason
	}
	return n
}

// TeamTree is the team's hierarchy: roots (the lead, sessions without a
// parent in the team) with their workers and sub-agents below.
func (h *Hub) TeamTree(id string) ([]*Node, error) {
	all, err := h.db.TeamSessions(id)
	if err != nil {
		return nil, err
	}
	nodes := map[string]*Node{}
	for _, x := range all {
		nodes[x.ID] = h.node(x)
	}
	roots := []*Node{}
	for _, x := range all {
		if p := nodes[x.Parent]; p != nil && x.Parent != x.ID {
			p.Children = append(p.Children, nodes[x.ID])
		} else {
			roots = append(roots, nodes[x.ID])
		}
	}
	return roots, nil
}

// SessionTree is a session with everything below it (workers it
// delegated to, forks, sub-agents).
func (h *Hub) SessionTree(id string) (*Node, error) {
	x, err := h.db.Session(id)
	if errors.Is(err, store.ErrNotFound) {
		x = h.EnsureRow(id)
		if x.Agent == "" {
			return nil, fmt.Errorf("no session %s", id)
		}
	} else if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var build func(x store.Session) *Node
	build = func(x store.Session) *Node {
		n := h.node(x)
		seen[x.ID] = true
		kids, _ := h.db.Children(x.ID)
		for _, k := range kids {
			if !seen[k.ID] {
				n.Children = append(n.Children, build(k))
			}
		}
		return n
	}
	return build(x), nil
}
