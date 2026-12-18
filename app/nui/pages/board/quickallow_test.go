package board

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// The Overview's one-click Allow answers only what "Allow all" may: a
// mode request, a dangerous request, a question, a workflow limit or a
// confirm item opens its card instead.
func TestOverviewQuickAllowOnlyPlain(t *testing.T) {
	w, err := sample.New(false).Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]client.Approval{}
	for _, ap := range w.Approvals {
		kinds[ap.ID] = ap
	}
	plain, other := 0, 0
	for _, it := range client.NeedsYouItems(w.Attention) {
		ap, ok := kinds[it.ApprovalID]
		if it.Kind != client.AttentionApproval || !ok {
			continue
		}
		want := ap.Batchable() && !ap.Danger && !it.HighRisk
		if got := quickAllow(w, it); got != want {
			t.Errorf("%s (%s, danger %v): quick allow %v", ap.ID, ap.Kind, ap.Danger, got)
		}
		if want {
			plain++
		} else {
			other++
		}
	}
	if plain == 0 || other == 0 {
		t.Fatalf("the sample should have both: %d plain, %d other", plain, other)
	}
	if quickAllow(w, client.AttentionItem{Kind: client.AttentionApproval, ApprovalID: "ap-7"}) {
		t.Fatal("a request for bypass is allowed with one click")
	}
}
