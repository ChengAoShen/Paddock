package team

import (
	"context"
	"fmt"
	"slices"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

const delegatedApprovalWait = time.Minute

func modeWithinCeiling(mode, ceiling string) bool {
	order := []string{agentd.ModePlan, agentd.ModeAsk, agentd.ModeEdit, agentd.ModeAuto, agentd.ModeBypass}
	mode, ceiling = agentd.NormalizeMode(mode), agentd.NormalizeMode(ceiling)
	if ceiling == "" {
		ceiling = agentd.ModeAsk
	}
	rank := slices.Index(order, mode)
	return rank >= 0 && rank <= slices.Index(order, ceiling)
}

// ApprovalDelegate is the agent authorized to answer during the initial window.
func (h *Hub) ApprovalDelegate(a agentd.Approval) string {
	if a.Created.IsZero() || time.Since(a.Created) >= delegatedApprovalWait || len(a.Danger) != 0 {
		return ""
	}
	if a.Type != agentd.ApprovalPermission && a.Type != agentd.ApprovalMode {
		return ""
	}
	member, err := h.db.Session(a.Session)
	if err != nil || member.Kind != store.KindAgent || member.Team == "" || member.DelegatedBy == store.ToHuman || member.DelegatedBy == member.ID {
		return ""
	}
	lead, err := h.db.Session(member.DelegatedBy)
	if err != nil || lead.Team != member.Team || lead.Kind != store.KindAgent {
		return ""
	}
	if a.Type == agentd.ApprovalMode && (a.Mode == nil || !modeWithinCeiling(a.Mode.Mode, h.settings(member.Team).Mode)) {
		return ""
	}
	return lead.ID
}

func (h *Hub) notifyApprovalDelegate(member store.Session, a agentd.Approval) {
	lead := h.ApprovalDelegate(a)
	if lead == "" || !h.m.ApprovalPending(a.Session, a.ID) {
		return
	}
	detail := a.Command
	if a.Mode != nil {
		detail = fmt.Sprintf("%s (%s): %s", a.Mode.Mode, a.Mode.Duration, a.Mode.Reason)
	}
	_, _ = h.Send(store.BusMessage{Team: member.Team, From: member.ID, FromName: member.Name,
		To: lead, Kind: "approval", Text: fmt.Sprintf("Approval %s: %s\n%s\nUse answer_approval with allow or deny within one minute.", a.ID, a.ToolCall.Title, detail)}, []string{lead})
	time.AfterFunc(time.Until(a.Created.Add(delegatedApprovalWait)), func() {
		h.qmu.Lock()
		closed := h.closed
		h.qmu.Unlock()
		if closed {
			return
		}
		for _, pending := range h.m.Approvals() {
			if pending.ID == a.ID {
				h.teamEvent(member.Team, "approval", pending)
				break
			}
		}
	})
}

func (h *Hub) answerDelegatedApproval(ctx context.Context, lead, id, decision, reason string) (mcpbus.Result, error) {
	if decision != "allow" && decision != "deny" {
		return mcpbus.Errorf("decision must be allow or deny"), nil
	}
	for _, a := range h.m.Approvals() {
		if a.ID == id && h.ApprovalDelegate(a) == lead {
			if err := h.m.AnswerWith(ctx, id, agentd.AnswerRequest{Decision: decision, Reason: reason, By: "delegator"}); err != nil {
				return mcpbus.Errorf("%v", err), nil
			}
			return mcpbus.Text("Approval answered."), nil
		}
	}
	return mcpbus.Errorf("approval is not assigned to you or its answer window ended"), nil
}
