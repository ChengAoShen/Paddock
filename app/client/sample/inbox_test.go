package sample

import (
	"testing"
	"time"

	"paddock/app/client"
)

// The sample workspace has every reason: an approval, a question, an
// error, a message and a finish.
func TestInboxSampleHasEveryReason(t *testing.T) {
	m := New(true)
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	items := client.Inbox(w, client.InboxMarks{}, time.Now())
	got := map[client.InboxReason]bool{}
	for _, i := range items {
		got[i.Reason] = true
	}
	for _, r := range []client.InboxReason{client.InboxApproval, client.InboxQuestion, client.InboxError, client.InboxMessage, client.InboxFinished} {
		if !got[r] {
			t.Errorf("no %s item in the sample inbox: %+v", r, items)
		}
	}
	for _, i := range items {
		if i.SessionID == "a-tests" || i.SessionID == "a-explore" {
			t.Errorf("a sub-agent is not in the inbox: %+v", i)
		}
	}
}
