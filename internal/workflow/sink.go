package workflow

import (
	"context"
	"errors"
	"sync/atomic"

	"paddock/internal/acp"
	"paddock/internal/agentd"
)

// AgentdSink puts limit items into agentd's approval queue (type
// workflow_limit), so they are listed, pushed and answered (one by one,
// in a batch that names the type, from the phone) like permission and
// question items. An answer there calls Engine.Answer. Rules and modes
// never answer them (agentd.AddExternal).
type AgentdSink struct {
	M *agentd.Manager
	e atomic.Pointer[Engine]
}

// Bind sets the engine answers go to (Install does it after Open).
func (s *AgentdSink) Bind(e *Engine) { s.e.Store(e) }

// Add queues p in agentd.
func (s *AgentdSink) Add(p Pending) {
	a := agentd.Approval{ID: p.ID, Type: agentd.ApprovalWorkflowLimit, Created: p.Created,
		Project: p.Project, Team: p.Team, Name: p.RunName,
		ToolCall: acp.ToolCall{ToolCallID: p.Run, Title: p.Message, Kind: "other"},
		Options: []acp.PermissionOption{
			{OptionID: "continue", Name: "Continue", Kind: acp.AllowOnce},
			{OptionID: "stop", Name: "Stop", Kind: acp.RejectOnce},
		}}
	a.Facts.Title = p.Message
	if err := s.M.AddExternal(a, s.answer); err != nil {
		if e := s.e.Load(); e != nil && e.log != nil {
			e.log.Warn("workflow: queue limit item in agentd", "id", p.ID, "err", err)
		}
	}
}

// Remove withdraws an item that ended in the engine (answered on
// /v1/workflows/approvals, or its run resumed or stopped).
func (s *AgentdSink) Remove(id, decision string) {
	res := agentd.Resolution{Outcome: "cancelled", By: "workflow"}
	switch decision {
	case "continue", "resumed":
		res.Outcome, res.OptionID, res.Kind = "selected", "continue", acp.AllowOnce
	case "stop":
		res.Outcome, res.OptionID, res.Kind = "selected", "stop", acp.RejectOnce
	}
	s.M.RemoveExternal(id, res)
}

func (s *AgentdSink) answer(_ context.Context, a agentd.Approval, req agentd.AnswerRequest) (agentd.Resolution, error) {
	e := s.e.Load()
	if e == nil {
		return agentd.Resolution{}, errors.New("workflow engine is starting")
	}
	_, err := e.Answer(a.ID, AnswerRequest{Decision: req.Decision})
	if err == nil {
		return agentd.Resolution{}, nil
	}
	e.mu.Lock()
	_, still := e.pending[a.ID]
	e.mu.Unlock()
	if still {
		return agentd.Resolution{}, err // nothing happened: keep the card
	}
	// The item was taken but resuming or stopping the run failed: the
	// card goes, the run shows the error.
	return agentd.Resolution{Reason: err.Error()}, nil
}
