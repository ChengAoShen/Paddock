package home

import (
	"testing"
)

// An approval in the Overview's "Needs you" opens the card that answers
// it on the board and in the conversation (approvals.Item), over the
// widget: the same card everywhere.
func TestNeedsWidgetOpensTheApprovalCard(t *testing.T) {
	_, _, tt := botOnHome(t)
	if tt.HasText("Allow once") {
		t.Fatal("a card shows before the row is pressed")
	}
	if err := tt.Click("rm -rf internal/auth/testdata/legacy"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for range 3 {
		tt.Frame()
	}
	for _, s := range []string{"Allow once", "Deny"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in the card: %q", s, tt.Texts())
		}
	}
}
