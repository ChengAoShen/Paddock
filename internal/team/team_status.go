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
	// Reviews are its review rules (review.go).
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
	h.reviews.migrateReviews(id)
	t, err := h.db.Team(id)
	if err != nil {
		return TeamStatus{}, fmt.Errorf("no team %s", id)
	}
	ts := TeamStatus{Team: t, Members: []MemberState{}, Reviews: h.settings(id).Reviews}
	if task, err := h.db.Task(t.Task); err == nil {
		ts.TaskInfo = &task
	}
	src := h.sources()
	all, _ := h.db.TeamSessions(id)
	subs := map[string]int{}
	for _, x := range all {
		if x.Kind == store.KindSubagent {
			subs[x.Parent]++
		}
	}
	adv, hasAdv := h.advisorOf(id)
	if hasAdv {
		ts.Advisor = h.advisorStatus(id, adv)
	}
	var counted []agents.Agent // the team's state is derived from these
	waiting := false
	for _, x := range all {
		meta := src.metas[x.ID]
		if x.Kind == store.KindAdvisor && hasAdv && x.ID == adv.Session {
			// Shown with the team, never counted as a teammate at work.
			ms := MemberState{Session: x, Live: ts.Advisor.Status, Usage: h.db.GetUsage(x.ID), Machine: device(x)}
			if meta != nil {
				ms.Offline = meta.Offline
			}
			ts.Members = append(ts.Members, ms)
			continue
		}
		if x.Kind == store.KindSubagent {
			if x.Status != agents.ProcHandedOff {
				counted = append(counted, src.agentOf(x, t.Task, ""))
			}
			continue
		}
		if x.Kind != store.KindAgent {
			continue
		}
		ms := MemberState{Session: x, Live: process(x, meta), Approvals: src.approvals[x.ID], Usage: h.db.GetUsage(x.ID), Subagents: subs[x.ID],
			Machine: device(x)}
		if meta != nil {
			ms.Offline, ms.StopReason = meta.Offline, meta.StopReason
		}
		ms.Merge = h.mergeRecord(x.ID)
		ms.Step = h.stepOf(x.ID)
		ts.Members = append(ts.Members, ms)
		ts.Approvals += ms.Approvals
		if x.Status == agents.ProcHandedOff {
			continue
		}
		counted = append(counted, src.agentOf(x, t.Task, ""))
		if ms.Approvals > 0 || ms.Live == agents.ProcWaiting {
			waiting = true
		}
	}
	ts.State = teamState(counted, t.Status == "done", waiting)
	if msgs, err := h.db.TeamMessages(id, 0); err == nil {
		ts.Messages = len(msgs)
	}
	if in, err := h.db.Inbox(store.ToHuman, true); err == nil {
		for _, m := range in {
			if m.Team == id && forPerson(m) {
				ts.UnreadForYou++
			}
		}
	}
	if ds, err := h.db.Deliverables(id, ""); err == nil {
		ts.Deliverables = len(withoutWorkingFiles(ds))
	}
	ts.Machines = h.machines(ts.Members)
	if at := h.acceptedAt(id); !at.IsZero() {
		ts.Accepted = &at
	}
	return ts, nil
}

// teamState is TeamStatus.State, in the words the board has always read
// (working, waiting, attention, done, idle), from agents.TaskState over
// the team's agents (members and their sub-agents; not the advisor, not
// handed-off members). done: the lead reported done. Acceptance is not
// passed: the board shows it separately (TeamStatus.Accepted).
// waiting: some member has an approval pending or its program waits
// ("waiting"); a member needing you for a blocked or failed report is
// "attention".
func teamState(members []agents.Agent, done, waiting bool) string {
	switch agents.TaskState(members, false, done) {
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

// Node is one node of a team or session tree: lead → workers → sub-agents.
type Node struct {
	Session string `json:"session"`
	Kind    string `json:"kind"`
	Role    string `json:"role,omitempty"`
	Name    string `json:"name,omitempty"`
	// NameSource: user, delegate, auto, subagent, fallback or system.
	NameSource  string  `json:"name_source,omitempty"`
	DelegatedBy string  `json:"delegated_by,omitempty"`
	Task        string  `json:"task,omitempty"`
	Agent       string  `json:"agent,omitempty"`
	Model       string  `json:"model,omitempty"`
	Status      string  `json:"status,omitempty"`
	Title       string  `json:"title,omitempty"`
	Branch      string  `json:"branch,omitempty"`
	Origin      string  `json:"origin,omitempty"`
	Report      string  `json:"report,omitempty"`
	Summary     string  `json:"summary,omitempty"`
	Children    []*Node `json:"children"`

	// Edge styles the link to the parent on the board: "split" for a line
	// split off it.
	Edge string `json:"edge,omitempty"`
	// StopReason is "idle" for a member stopped after being idle (reclaim.go).
	StopReason string `json:"stop_reason,omitempty"`
}

func (h *Hub) node(x store.Session) *Node {
	edge := ""
	if x.Origin == "split" {
		edge = "split"
	}
	n := &Node{Edge: edge, Session: x.ID, Kind: x.Kind, Role: x.Role, Name: x.Name, NameSource: x.NameSource, DelegatedBy: x.DelegatedBy,
		Task: x.TaskText, Agent: x.Agent, Model: x.Model, Status: x.Status,
		Title: x.Title, Branch: x.Branch, Origin: x.Origin, Report: x.ReportStatus, Summary: x.ReportSummary, Children: []*Node{}}
	meta := h.meta(x.ID)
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
		x = h.ensureRow(id)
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
