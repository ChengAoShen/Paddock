package main

import (
	"context"
	"errors"
	"strings"

	"paddock/app/client"
)

// Approvals beyond one answer at a time: scoped and batch answers, standing
// rules and permission modes (CONCEPTS.md §5.5). The mock source has them
// all; agentd's endpoints for rules, batch answers and modes are coming
// (docs/PLAN.md), so until then a live source gets fallbacks: batches are
// answered one by one, a rejection's reason is sent to the agent as a
// message, and rules and live mode switches say they are not supported.

func (p *Paddock) approver() (client.Approver, bool) {
	a, ok := p.source().(client.Approver)
	return a, ok
}

// AnswerWith answers an approval with a scope for "always allow" and a
// reason for a rejection.
func (p *Paddock) AnswerWith(ctx context.Context, in client.AnswerInput) error {
	if a, ok := p.approver(); ok {
		return a.AnswerWith(ctx, in)
	}
	src := p.source()
	if len(in.Answers) > 0 {
		return client.ErrUnsupported // answering questions needs agentd's endpoint (docs/PLAN.md)
	}
	sid := ""
	if in.Reason != "" {
		if w, err := src.Workspace(ctx); err == nil {
			for _, ap := range w.Approvals {
				if ap.ID == in.ID {
					sid = ap.SessionID
				}
			}
		}
	}
	if err := src.Answer(ctx, in.ID, in.Decision); err != nil {
		return err
	}
	if sid != "" && strings.HasPrefix(in.Decision, "reject") {
		return src.Prompt(ctx, sid, client.PromptInput{Text: "I denied that request: " + in.Reason})
	}
	return nil
}

// AnswerBatch answers several approvals the same way.
func (p *Paddock) AnswerBatch(ctx context.Context, ids []string, decision string) error {
	if a, ok := p.approver(); ok {
		return a.AnswerBatch(ctx, ids, decision)
	}
	var errs []error
	for _, id := range ids {
		if err := p.source().Answer(ctx, id, decision); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Rules lists the standing approval rules.
func (p *Paddock) Rules(ctx context.Context) ([]client.Rule, error) {
	if a, ok := p.approver(); ok {
		return a.Rules(ctx)
	}
	return nil, client.ErrUnsupported
}

// SaveRule adds a rule (no id) or replaces one.
func (p *Paddock) SaveRule(ctx context.Context, r client.Rule) (*client.Rule, error) {
	if a, ok := p.approver(); ok {
		return a.SaveRule(ctx, r)
	}
	return nil, client.ErrUnsupported
}

// DeleteRule removes a rule.
func (p *Paddock) DeleteRule(ctx context.Context, id string) error {
	if a, ok := p.approver(); ok {
		return a.DeleteRule(ctx, id)
	}
	return client.ErrUnsupported
}

// SetMode switches a session's permission mode (ask, edits, plan, bypass)
// live; minutes > 0 time-boxes it.
func (p *Paddock) SetMode(ctx context.Context, sessionID, mode string, minutes int) error {
	if a, ok := p.approver(); ok {
		return a.SetMode(ctx, sessionID, mode, minutes)
	}
	return client.ErrUnsupported
}

// CommandPattern suggests the pattern "always allow this kind of command"
// saves: "go test ./..." → "go test *".
func (p *Paddock) CommandPattern(cmd string) string { return client.CommandPattern(cmd) }
