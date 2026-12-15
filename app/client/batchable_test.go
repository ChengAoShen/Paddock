package client

import "testing"

// "Allow all" answers plain permission requests only.
func TestBatchable(t *testing.T) {
	for _, c := range []struct {
		ap   Approval
		want bool
	}{
		{Approval{Kind: "execute"}, true},
		{Approval{Kind: "edit", ReadOnly: true}, true},
		{Approval{Kind: "execute", Danger: true}, false},
		{Approval{Kind: "mode"}, false},
		{Approval{Kind: "switch_mode"}, false},
		{Approval{Kind: "question"}, false},
		{Approval{Kind: "workflow_limit", Limit: &LimitInfo{}}, false},
		{Approval{Kind: "continue"}, false},
		{Approval{Kind: "confirm"}, false},
	} {
		if got := c.ap.Batchable(); got != c.want {
			t.Errorf("%+v: Batchable %v, want %v", c.ap, got, c.want)
		}
	}
}
