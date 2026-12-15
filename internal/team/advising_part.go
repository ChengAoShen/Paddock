package team

import (
	"context"
	"errors"

	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// Advising is what the core asks of the advisor and review part
// (internal/team/advisor): the advisor's session, consulting it, the
// review gate a done report passes, and reviews. Without one a team has
// no advisor and no reviews.
type Advising interface {
	// StartAdvisor starts the advisor of team beside its lead.
	StartAdvisor(ctx context.Context, team string, lead store.Session, c AdvisorConfig) (AdvisorConfig, error)
	// DropAdvisor ends a team's advisor session (its team went).
	DropAdvisor(ctx context.Context, team string, c AdvisorConfig)
	// AddAdvisor gives a team an advisor.
	AddAdvisor(ctx context.Context, team string, spec AdvisorSpec) (TeamStatus, error)
	// Consult is the consult tool.
	Consult(me store.Session, question, extra string) (mcpbus.Result, error)
	// ReviewGate runs the done review of a report: handled says the
	// report was held (or will be decided later) and res is the tool
	// result; else the report goes on, with mark when the reviews ran out.
	ReviewGate(me store.Session, in ReportIn) (res mcpbus.Result, handled bool, mark string)
	// SetReviewRule puts the rule on a team's agent.
	SetReviewRule(ctx context.Context, session string, spec ReviewRuleSpec) (ReviewRule, error)
	// Review asks for one review of session's changes.
	Review(ctx context.Context, session string, req ReviewRequest) (ReviewStarted, error)
}

// errNoAdvising: the Hub has no advisor part.
var errNoAdvising = errors.New("advisors and reviews are not available here")

// HandleAdvising installs the advisor and review part.
func (h *Hub) HandleAdvising(a Advising) { h.hooks.advising = a }

func (h *Hub) startAdvisor(ctx context.Context, team string, lead store.Session, c AdvisorConfig) (AdvisorConfig, error) {
	if h.hooks.advising == nil {
		return c, errNoAdvising
	}
	return h.hooks.advising.StartAdvisor(ctx, team, lead, c)
}

func (h *Hub) dropAdvisor(ctx context.Context, team string, c AdvisorConfig) {
	if h.hooks.advising != nil {
		h.hooks.advising.DropAdvisor(ctx, team, c)
	}
}

// AddAdvisor gives a team an advisor (the advisor part).
func (h *Hub) AddAdvisor(ctx context.Context, team string, spec AdvisorSpec) (TeamStatus, error) {
	if h.hooks.advising == nil {
		return TeamStatus{}, errNoAdvising
	}
	return h.hooks.advising.AddAdvisor(ctx, team, spec)
}

func (h *Hub) consult(me store.Session, question, extra string) (mcpbus.Result, error) {
	if h.hooks.advising == nil {
		return mcpbus.Errorf("%v", errNoAdvising), nil
	}
	return h.hooks.advising.Consult(me, question, extra)
}

func (h *Hub) reviewGate(me store.Session, in ReportIn) (mcpbus.Result, bool, string) {
	if h.hooks.advising == nil {
		return mcpbus.Result{}, false, ""
	}
	return h.hooks.advising.ReviewGate(me, in)
}

// SetReviewRule puts the rule on a team's agent (session) or, with of "",
// on all its working agents (the advisor part).
func (h *Hub) SetReviewRule(ctx context.Context, session string, spec ReviewRuleSpec) (ReviewRule, error) {
	if h.hooks.advising == nil {
		return ReviewRule{}, errNoAdvising
	}
	return h.hooks.advising.SetReviewRule(ctx, session, spec)
}

// Review asks for one review of session's changes (the action; the rules
// "review" kind calls it too; the advisor part).
func (h *Hub) Review(ctx context.Context, session string, req ReviewRequest) (ReviewStarted, error) {
	if h.hooks.advising == nil {
		return ReviewStarted{}, errNoAdvising
	}
	return h.hooks.advising.Review(ctx, session, req)
}
