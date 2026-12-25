package client

import (
	"encoding/json"
	"strings"
	"time"
)

// Every proposal waits in one place: the Hub's approval queue. A proposal
// (a rule, a plan change, a retry, a review, a batch) is a confirm item
// there (Approval.Kind "confirm") that carries the whole proposal
// (Approval.Proposal): the report page, the Secretary's chat, the
// approvals page and the Overview all render these items, and answer them
// with AnswerWith (DecisionConfirm or DecisionDismiss). The Hub applies a
// confirm, and only if what it acts on is as when proposed.

// Proposal types and who proposed one, as the Hub says them
// (internal/team/secretary queue.go).
const (
	ProposalRule = "rule"
	ProposalPlan = "plan"
	ProposalWork = "work"

	ProposedBySecretary   = "secretary"
	ProposedByPersonQuick = "person-quick"

	// The two answers to a proposal.
	DecisionConfirm = "confirm"
	DecisionDismiss = "dismiss"
)

// Proposal mirrors secretary.QueuedProposal: one of Rule, Plan, Work.
type Proposal struct {
	ID          string                `json:"id"`
	Type        string                `json:"type"`
	ProposedBy  string                `json:"proposed_by"`
	WhoApproves string                `json:"who_approves"`
	Created     time.Time             `json:"created"`
	Rule        *ApprovalRuleProposal `json:"rule,omitempty"`
	Plan        *PlanProposal         `json:"plan,omitempty"`
	Work        *WorkProposal         `json:"work,omitempty"`
}

// Stale: a confirm found what it acts on changed; Err says so.
func (p Proposal) Stale() bool {
	return p.Plan != nil && p.Plan.Stale || p.Work != nil && p.Work.Stale
}

// Err is what went wrong at its last confirm ("" none).
func (p Proposal) Err() string {
	switch {
	case p.Plan != nil:
		return p.Plan.Error
	case p.Work != nil:
		return p.Work.Error
	}
	return ""
}

// Reason is why it was proposed.
func (p Proposal) Reason() string {
	switch {
	case p.Rule != nil:
		return p.Rule.Reason
	case p.Plan != nil:
		return p.Plan.Reason
	case p.Work != nil:
		return p.Work.Reason
	}
	return ""
}

// proposalOf reads a confirm item's proposal (nil when it carries none: an
// older Hub's item).
func proposalOf(raw json.RawMessage) *Proposal {
	if len(raw) == 0 {
		return nil
	}
	var p Proposal
	if json.Unmarshal(raw, &p) != nil || p.Rule == nil && p.Plan == nil && p.Work == nil {
		return nil
	}
	return &p
}

// ProposalItems are the proposals waiting in the queue, oldest first.
func ProposalItems(w *Workspace) []Approval {
	if w == nil {
		return nil
	}
	var out []Approval
	for _, a := range w.Approvals {
		if a.Kind == "confirm" && a.Proposal != nil {
			out = append(out, a)
		}
	}
	return out
}

// ProposalItem is the queue's item of the proposal of typ with id.
func ProposalItem(w *Workspace, typ, id string) (Approval, bool) {
	for _, a := range ProposalItems(w) {
		if a.Proposal.Type == typ && a.Proposal.ID == id {
			return a, true
		}
	}
	return Approval{}, false
}

// IsProposalItem: id is a proposal's item in the queue.
func IsProposalItem(id string) bool { return strings.HasPrefix(id, "proposal-") }
