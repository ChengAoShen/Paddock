package client

import (
	"testing"
)

func TestMessageDoesNotRequireTaskAttention(t *testing.T) {
	w := &Workspace{Attention: []AttentionItem{{Kind: AttentionMessage, TaskID: "work", SessionID: "lead"}}}
	if HasTaskAttention(w, "work") || len(AttentionForSession(w, "lead")) != 1 {
		t.Fatalf("unread message must appear only as a message: %+v", w.Attention)
	}
	// A 0.0.22 Hub's finished work to accept is dropped: no acceptance.
	if got := withoutAcceptance(append(w.Attention, AttentionItem{Kind: "review", SubKind: "accept", TaskID: "work"})); len(got) != 1 {
		t.Fatalf("an older Hub's acceptance item kept: %+v", got)
	}
	w.Attention = append(w.Attention, AttentionItem{Kind: AttentionApproval, TaskID: "work"})
	MarkNeedsYou(w.Attention)
	if !HasTaskAttention(w, "work") || NeedsYouCount(w.Attention) != 1 {
		t.Fatal("an approval needs you")
	}
}
