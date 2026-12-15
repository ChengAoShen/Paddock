package client

import (
	"testing"
)

func TestMessageDoesNotRequireTaskAttention(t *testing.T) {
	w := &Workspace{Attention: []AttentionItem{{Kind: AttentionMessage, TaskID: "work", SessionID: "lead"}}}
	if HasTaskAttention(w, "work") || len(AttentionForSession(w, "lead")) != 1 {
		t.Fatalf("unread message must appear only as a message: %+v", w.Attention)
	}
	w.Attention = append(w.Attention, AttentionItem{Kind: AttentionReview, TaskID: "work"})
	MarkNeedsYou(w.Attention) // as the Hub says of each
	if HasTaskAttention(w, "work") || NeedsYouCount(w.Attention) != 0 {
		t.Fatal("finished work awaiting review is 待验收, not needs you")
	}
	w.Attention = append(w.Attention, AttentionItem{Kind: AttentionApproval, TaskID: "work"})
	MarkNeedsYou(w.Attention)
	if !HasTaskAttention(w, "work") || NeedsYouCount(w.Attention) != 1 {
		t.Fatal("an approval needs you")
	}
}
