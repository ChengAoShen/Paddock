package agentd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"paddock/internal/acp"
)

// ApprovalWorkflowLimit is a workflow run that hit one of its limits
// (iterations, duration, cost) and asks whether to go on. Raised by the
// workflow engine through AddExternal; options continue (allow_once) and
// stop (reject_once).
const ApprovalWorkflowLimit = "workflow_limit"

// ExternalAnswer is called when a person answers an external item (one
// or a batch, from any client: desktop, CLI, phone). req.Decision is the
// picked option's id. It returns how the item ended (Outcome, OptionID,
// Kind; ID, Type and By are filled in). On error the item stays pending.
type ExternalAnswer func(ctx context.Context, a Approval, req AnswerRequest) (Resolution, error)

func (svc *approvalSvc) AddExternal(a Approval, answer ExternalAnswer) error {
	switch {
	case a.ID == "" || answer == nil:
		return errors.New("external approval needs an id and an answer func")
	case a.Type == "" || a.Type == ApprovalPermission || a.Type == ApprovalMode || a.Type == ApprovalQuestion:
		return fmt.Errorf("external approval type %q is reserved", a.Type)
	case len(a.Options) == 0:
		return errors.New("external approval needs options")
	}
	if a.Created.IsZero() {
		a.Created = time.Now().UTC()
	}
	a.ext, a.ch = answer, nil
	svc.addApproval(&a)
	svc.feed(FeedApproval, a.Session, a)
	return nil
}

func (svc *approvalSvc) RemoveExternal(id string, res Resolution) bool {
	svc.mu.Lock()
	a := svc.pending[id]
	if a == nil || a.ext == nil {
		svc.mu.Unlock()
		return false
	}
	delete(svc.pending, id)
	svc.mu.Unlock()
	res.ID, res.Type = a.ID, a.Type
	if res.Outcome == "" {
		res.Outcome = "cancelled"
	}
	svc.feed(FeedResolved, a.Session, res)
	return true
}

// answerExternal answers an item AddExternal queued (already taken off
// the queue; put back on failure).
func (svc *approvalSvc) answerExternal(ctx context.Context, a *Approval, req AnswerRequest) error {
	by := req.By
	if by == "" {
		by = "user"
	}
	if by != "user" && by != "batch" {
		svc.addApproval(a)
		return fmt.Errorf("%s items are answered by a person only", a.Type)
	}
	d := normDecision(req.Decision)
	switch d { // no rules for these: "always" means once
	case acp.AllowAlways:
		d = acp.AllowOnce
	case acp.RejectAlways:
		d = acp.RejectOnce
	}
	o, ok := acp.PickOption(a.Options, d)
	if !ok {
		svc.addApproval(a)
		return fmt.Errorf("no option %q", req.Decision)
	}
	req.Decision, req.By, req.Scope, req.Rule, req.RuleID = o.OptionID, by, "", nil, ""
	res, err := a.ext(ctx, *a, req)
	if err != nil {
		svc.addApproval(a)
		return err
	}
	res.ID, res.Type, res.By, res.Auto = a.ID, a.Type, by, false
	if res.Outcome == "" {
		res.Outcome, res.OptionID, res.Kind = "selected", o.OptionID, o.Kind
	}
	if strings.HasPrefix(o.Kind, "reject") && res.Reason == "" {
		res.Reason = strings.TrimSpace(req.Reason)
	}
	svc.feed(FeedResolved, a.Session, res)
	return nil
}

// AddExternal puts an item that is not a session's request into the
// approval queue: it is listed by GET /v1/approvals, sent on the feed
// (so it reaches push and the phone like any other card), and answered
// with POST /v1/approvals/{id} or a batch. Answering calls answer; only a
// person can answer it: rules, modes (bypass, auto-edit) and batch
// selectors that do not name its type never do.
//
// a needs an ID and a Type other than permission, mode or question, and
// Options for the answers it takes. Session may be empty.
func (m *Manager) AddExternal(a Approval, answer ExternalAnswer) error {
	return m.approvalSvc.AddExternal(a, answer)
}

// RemoveExternal withdraws an external item that ended elsewhere (its
// owner answered or dropped it); res says how (Outcome defaults to
// cancelled). It reports whether the item was pending.
func (m *Manager) RemoveExternal(id string, res Resolution) bool {
	return m.approvalSvc.RemoveExternal(id, res)
}
