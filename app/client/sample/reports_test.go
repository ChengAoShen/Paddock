package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

// The sample's reports are the person's: one a task, from its lead.
func TestMockReports(t *testing.T) {
	ctx := context.Background()
	m := New(false)
	rs, err := m.Reports(ctx, 0)
	if err != nil || len(rs) != 4 {
		t.Fatalf("%d reports, %v", len(rs), err)
	}
	tasks := map[string]bool{}
	for i, r := range rs {
		if i > 0 && r.Time.After(rs[i-1].Time) {
			t.Fatal("not newest first")
		}
		if r.By != "you" || tasks[r.TaskID] {
			t.Fatalf("not one report a task, to the person: %+v", r)
		}
		tasks[r.TaskID] = true
	}
	if err := m.AnswerReport(ctx, "t22", " "); err == nil {
		t.Fatal("an answer with no words")
	}
	if err := m.AnswerReport(ctx, "t22", "Fall back to the password."); err != nil {
		t.Fatal(err)
	}
	rs, _ = m.Reports(ctx, 2)
	if len(rs) != 2 {
		t.Fatalf("limit: %d", len(rs))
	}
	for _, r := range rs {
		if r.ID == "t22" && (r.State != client.ReportSentBack || r.Open() || r.Comment != "Fall back to the password.") {
			t.Fatalf("answered: %+v", r)
		}
	}
}
