package client

import (
	"slices"
	"time"

	"paddock/internal/agents"
)

// AttentionKind classifies the items of Workspace.Attention, the Hub's
// one Needs-You queue (internal/team/attention.go).
type AttentionKind string

const (
	AttentionApproval     AttentionKind = agents.AttentionApproval
	AttentionBlocked      AttentionKind = agents.AttentionBlocked
	AttentionDeadlineRisk AttentionKind = agents.AttentionDeadlineRisk
	AttentionMessage      AttentionKind = agents.AttentionMessage
)

// AttentionItem is one item in the unified "Needs You" triage queue.
type AttentionItem struct {
	ID            string        `json:"id"`
	Kind          AttentionKind `json:"kind"`
	SubKind       string        `json:"sub_kind,omitempty"`
	HighRisk      bool          `json:"high_risk,omitempty"`
	SessionID     string        `json:"session_id,omitempty"`
	TeamID        string        `json:"team_id,omitempty"`
	TaskID        string        `json:"task_id,omitempty"`
	ProjectID     string        `json:"project_id,omitempty"`
	ProjectName   string        `json:"project_name,omitempty"`
	Agent         string        `json:"agent,omitempty"`
	Title         string        `json:"title"`
	Detail        string        `json:"detail,omitempty"`
	ApprovalID    string        `json:"approval_id,omitempty"`
	DeliverableID string        `json:"deliverable_id,omitempty"`
	Created       time.Time     `json:"created,omitzero"`
	// NeedsPerson: the Hub says it waits on the person's decision (an
	// approval, a block, a deadline at risk; not a message). Read it with
	// NeedsYou.
	NeedsPerson bool `json:"needs_you,omitempty"`
	// Ask is what the agent asks of the person in its own words, Doing
	// what it was asked to do and Progress how far it is, a line each; ""
	// where the Hub does not know (before 0.0.33: never).
	Ask      string `json:"ask,omitempty"`
	Doing    string `json:"doing,omitempty"`
	Progress string `json:"progress,omitempty"`
}

// GoesOnceSeen: an agent that is stuck, failed or stopped with an error:
// the Hub leaves it out once its conversation was opened. A merge conflict
// waits to be resolved.
func (it AttentionItem) GoesOnceSeen() bool {
	return it.Kind == AttentionBlocked && it.SubKind != "conflict"
}

// withoutAcceptance drops an older Hub's (0.0.22) finished work to accept
// (kind review) from its queue: there is no acceptance since 0.0.23.
func withoutAcceptance(items []AttentionItem) []AttentionItem {
	return slices.DeleteFunc(items, func(it AttentionItem) bool { return it.Kind == agents.AttentionReview })
}

// AttentionForSession returns the Attention items pointing at sessionID.
func AttentionForSession(w *Workspace, sessionID string) []AttentionItem {
	if w == nil || sessionID == "" {
		return nil
	}
	var out []AttentionItem
	for _, it := range w.Attention {
		if it.SessionID == sessionID {
			out = append(out, it)
		}
	}
	return out
}

// AttentionForTask returns the Attention items belonging to taskID (matching
// either TaskID or TeamID).
func AttentionForTask(w *Workspace, taskID string) []AttentionItem {
	if w == nil || taskID == "" {
		return nil
	}
	var out []AttentionItem
	for _, it := range w.Attention {
		if it.TaskID == taskID || it.TeamID == taskID {
			out = append(out, it)
		}
	}
	return out
}

// ActionableAttention preserves the task queue order for items requiring action.
func ActionableAttention(items []AttentionItem) []AttentionItem {
	var out []AttentionItem
	for _, item := range items {
		if item.Kind != AttentionMessage {
			out = append(out, item)
		}
	}
	return out
}

// HasTaskAttention reports whether a task has an item requiring action.
func HasTaskAttention(w *Workspace, taskID string) bool {
	for _, item := range AttentionForTask(w, taskID) {
		if item.NeedsYou() {
			return true
		}
	}
	return false
}

// NeedsYou: the item waits on the person's decision, as the Hub says
// (agents.NeedsYouKind; an agent's unread message to the person too, a
// report not).
func (it AttentionItem) NeedsYou() bool { return it.NeedsPerson }

// NeedsYouItems are the items that need the person (NeedsYou), in the
// queue's order: what the Overview's "Needs you" lists.
func NeedsYouItems(items []AttentionItem) []AttentionItem {
	var out []AttentionItem
	for _, it := range items {
		if it.NeedsYou() {
			out = append(out, it)
		}
	}
	return out
}

// NeedsYouOf is the one "needs you" number of a workspace: the sidebar,
// the top bar, the Overview, the tray, a phone's badge and ⌘J all show
// it. The Hub's queue lists the person's own items only (an approval an
// agent answers is not in it), so neither is any count of it.
func NeedsYouOf(w *Workspace) int {
	if w == nil {
		return 0
	}
	return NeedsYouCount(w.Attention)
}

// NeedsYouIn is NeedsYouOf for the items of the agents in scope and of
// their tasks: a project's, a team's.
func NeedsYouIn(w *Workspace, scope []Agent) int {
	ids, tasks := map[string]bool{}, map[string]bool{}
	for _, a := range scope {
		ids[a.ID] = true
		if a.TaskID != "" {
			tasks[a.TaskID] = true
		}
	}
	n := 0
	for _, it := range w.Attention {
		if it.NeedsYou() && (it.SessionID != "" && ids[it.SessionID] || it.SessionID == "" && tasks[it.TaskID]) {
			n++
		}
	}
	return n
}

// NeedsYouCount is how many of items need the person (NeedsYou).
func NeedsYouCount(items []AttentionItem) int {
	n := 0
	for _, it := range items {
		if it.NeedsYou() {
			n++
		}
	}
	return n
}
