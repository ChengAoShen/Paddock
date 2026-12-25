package home

import (
	"testing"

	"paddock/app/nui/nuitest"
)

// An approval in the Overview's "Needs you" opens the card that answers
// it on the board and in the conversation (approvals.Item), over the
// widget: the same card everywhere; a refresh leaves it open.
func TestNeedsWidgetOpensTheApprovalCard(t *testing.T) {
	a, _, tt := botOnHome(t)
	nuitest.Gone(t, tt, "Allow once")
	nuitest.Click(t, tt, "rm -rf internal/auth/testdata/legacy")
	nuitest.Want(t, tt, "Allow once", "Deny")
	a.Refresh()
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Allow once")
}
