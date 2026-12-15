package client

import (
	"encoding/json"
	"testing"
)

// A confirm item carries its proposal; the pages read it from the item.
func TestProposalOfConfirmItem(t *testing.T) {
	raw := json.RawMessage(`{"id":"wp1","type":"work","proposed_by":"secretary","who_approves":"person",
		"work":{"id":"wp1","kind":"retry","steps":[{"action":"retry","session":"s1","target":"w"}],"reason":"quota","stale":true,"error":"w moved on"}}`)
	ap := approvalOf(AgentdApproval{ID: "proposal-work-wp1", Type: "confirm", AgentName: "Secretary", Proposal: raw,
		ToolCall: AgentdToolCall{Title: "Work: retry w"}}, Agent{}, nil)
	if ap.Kind != "confirm" || ap.Proposal == nil || ap.Proposal.Work == nil || !ap.Proposal.Stale() || ap.Proposal.Err() != "w moved on" || ap.Proposal.Reason() != "quota" {
		t.Fatalf("%+v %+v", ap, ap.Proposal)
	}
	w := &Workspace{Approvals: []Approval{ap, {ID: "a1", Kind: "execute"}}}
	if items := ProposalItems(w); len(items) != 1 {
		t.Fatalf("items %+v", items)
	}
	if _, ok := ProposalItem(w, ProposalWork, "wp1"); !ok || !IsProposalItem(ap.ID) {
		t.Fatal("not found by type and id")
	}
	// An older Hub's confirm item carries none: no proposal card.
	if old := approvalOf(AgentdApproval{ID: "proposal-rule-r", Type: "confirm"}, Agent{}, nil); old.Proposal != nil {
		t.Fatalf("%+v", old.Proposal)
	}
}
