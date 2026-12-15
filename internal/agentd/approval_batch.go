package agentd

import (
	"context"
	"errors"
	"strings"
)

// Selector picks pending items for a batch answer; every field set must
// match. ReadOnly picks read-only (or not) requests.
type Selector struct {
	All      bool   `json:"all,omitempty"`
	Session  string `json:"session,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Team     string `json:"team,omitempty"`
	Task     string `json:"task,omitempty"`
	Project  string `json:"project,omitempty"`
	Node     string `json:"node,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Tool     string `json:"tool,omitempty"`
	Type     string `json:"type,omitempty"`
	ReadOnly *bool  `json:"read_only,omitempty"`
}

func (s Selector) empty() bool {
	return !s.All && s.Session == "" && s.Agent == "" && s.Team == "" && s.Task == "" && s.Project == "" && s.Node == "" &&
		s.Kind == "" && s.Tool == "" && s.Type == "" && s.ReadOnly == nil
}

func (s Selector) match(a Approval) bool {
	eq := func(want, have string) bool { return want == "" || strings.EqualFold(want, have) }
	typ := a.Type
	if typ == "" {
		typ = ApprovalPermission
	}
	return eq(s.Session, a.Session) && eq(s.Agent, a.Agent) && eq(s.Team, a.Team) && eq(s.Task, a.Task) &&
		eq(s.Project, a.Project) && eq(s.Node, a.Node) && eq(s.Kind, a.Kind) && eq(s.Tool, a.Tool) && eq(s.Type, typ) &&
		(s.ReadOnly == nil || *s.ReadOnly == a.ReadOnly)
}

// BatchRequest answers many items at once: by IDs, or by Select. Items
// picked either way are skipped when the answer would let something
// dangerous run (guard hits), or would answer a question or a mode
// request with anything but a rejection (unless Select.Type names them).
// External items (AddExternal: workflow limits) are picked by a selector
// only when Select.Type names their type.
type BatchRequest struct {
	IDs    []string  `json:"ids,omitempty"`
	Select *Selector `json:"select,omitempty"`
	AnswerRequest
}

// BatchItem is one item a batch skipped or failed to answer.
type BatchItem struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// BatchResult says what a batch did.
type BatchResult struct {
	Answered []string    `json:"answered"`
	Skipped  []BatchItem `json:"skipped,omitempty"`
	Failed   []BatchItem `json:"failed,omitempty"`
}

func (svc *approvalSvc) AnswerBatch(ctx context.Context, b BatchRequest) (BatchResult, error) {
	res := BatchResult{Answered: []string{}}
	if len(b.IDs) == 0 && (b.Select == nil || b.Select.empty()) {
		return res, errors.New("say which approvals: ids, or select (all, session, agent, team, task, project, node, kind, tool, type, read_only)")
	}
	if b.By == "" {
		b.By = "batch"
	}
	var picked []Approval
	all := svc.m.HumanApprovals()
	reject := isReject(b.Decision) || strings.EqualFold(b.Decision, "decline") || strings.EqualFold(b.Decision, "cancel")
	if len(b.IDs) > 0 {
		byID := map[string]Approval{}
		for _, a := range all {
			byID[a.ID] = a
		}
		for _, id := range b.IDs {
			a, ok := byID[id]
			if !ok {
				res.Failed = append(res.Failed, BatchItem{id, "no pending approval"})
				continue
			}
			// Ids are checked as a selector's picks are: a list sent by a
			// client must not allow what "Allow all" never may.
			if why := batchSkip(a, reject, ""); why != "" {
				res.Skipped = append(res.Skipped, BatchItem{a.ID, why})
				continue
			}
			picked = append(picked, a)
		}
	} else {
		for _, a := range all {
			if !b.Select.match(a) {
				continue
			}
			if why := batchSkip(a, reject, b.Select.Type); why != "" {
				res.Skipped = append(res.Skipped, BatchItem{a.ID, why})
				continue
			}
			picked = append(picked, a)
		}
	}
	for _, a := range picked {
		req := b.AnswerRequest
		if a.Type == ApprovalQuestion && isReject(req.Decision) {
			req.Decision = "decline"
		}
		if err := svc.AnswerWith(ctx, a.ID, req); err != nil {
			res.Failed = append(res.Failed, BatchItem{a.ID, err.Error()})
			continue
		}
		res.Answered = append(res.Answered, a.ID)
	}
	return res, nil
}

// batchSkip says why a batch answer leaves a alone ("" when it may answer
// it): an allow never covers a dangerous request, a mode request, a
// question or a workflow limit, whether picked by id or by a selector; a
// workflow limit is never answered in a batch unless named (named: the
// selector's Type).
func batchSkip(a Approval, reject bool, named string) string {
	typ := a.Type
	if typ == "" {
		typ = ApprovalPermission
	}
	switch {
	case !reject && len(a.Danger) > 0:
		return "dangerous: answer it on its own"
	case a.ext != nil && !strings.EqualFold(named, typ):
		return typ + ": answer it on its own"
	case !reject && typ != ApprovalPermission && !strings.EqualFold(named, typ):
		return typ + ": answer it on its own"
	}
	return ""
}

// AnswerBatch answers many pending items.
func (m *Manager) AnswerBatch(ctx context.Context, b BatchRequest) (BatchResult, error) {
	return m.approvalSvc.AnswerBatch(ctx, b)
}
