package client

import (
	"context"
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

// QuickProposal is a plan the person typed on the Overview, recognized
// there: an event by a time, or an automatic rule (Plan.Op "create",
// Plan.Kind "event" or "rule", Plan.Payload the event or the rule as the
// Hub keeps it). Confirm: the person's click was their yes, so the Hub
// applies it at once.
type QuickProposal struct {
	Plan    *PlanProposal `json:"plan"`
	Confirm bool          `json:"confirm,omitempty"`
}

// Proposer puts the person's own quick card in the queue as a proposal
// (ProposedByPersonQuick); with confirm the Hub applies it at once. The
// queue item's id comes back; an error with an id: it waits in the
// queue, saying why.
type Proposer interface {
	ProposeEvent(ctx context.Context, ev Deadline, confirm bool) (string, error)
	ProposeAutoRule(ctx context.Context, r AutoRule, confirm bool) (string, error)
}

func (l *Live) ProposeEvent(ctx context.Context, ev Deadline, confirm bool) (string, error) {
	raw, err := json.Marshal(ev)
	if err != nil {
		return "", err
	}
	return l.propose(ctx, QuickProposal{Confirm: confirm, Plan: &PlanProposal{Op: "create", Kind: "event", Title: ev.Title, At: ev.DeadlineAt,
		Project: ev.ProjectID, Payload: raw}})
}

func (l *Live) ProposeAutoRule(ctx context.Context, r AutoRule, confirm bool) (string, error) {
	x, err := l.wireOf(r)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(x)
	if err != nil {
		return "", err
	}
	return l.propose(ctx, QuickProposal{Confirm: confirm, Plan: &PlanProposal{Op: "create", Kind: "rule", Title: r.Name, Cron: r.When.Cron, Payload: raw}})
}

func (l *Live) propose(ctx context.Context, q QuickProposal) (string, error) {
	var out struct {
		Item string `json:"item"`
	}
	err := l.agentd.do(ctx, "POST", "/v1/proposals", q, &out)
	l.notify(Change{Kind: "workspace"})
	return out.Item, oldHub(err)
}
