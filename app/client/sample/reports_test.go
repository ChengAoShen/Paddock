package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

func TestMockReports(t *testing.T) {
	ctx := context.Background()
	m := New(false)
	rs, err := m.Reports(ctx, 0)
	if err != nil || len(rs) != 5 {
		t.Fatalf("%d reports, %v", len(rs), err)
	}
	for i := 1; i < len(rs); i++ {
		if rs[i].Time.After(rs[i-1].Time) {
			t.Fatal("not newest first")
		}
	}
	if err := m.AcceptReport(ctx, "t22"); err == nil {
		t.Fatal("a blocked report was accepted")
	}
	if err := m.SendBackReport(ctx, "t21", " "); err == nil {
		t.Fatal("a send-back with no comment")
	}
	if err := m.SendBackReport(ctx, "t21", "Add a test for expiry."); err != nil {
		t.Fatal(err)
	}
	rs, _ = m.Reports(ctx, 2)
	if len(rs) != 2 {
		t.Fatalf("limit: %d", len(rs))
	}
	for _, r := range rs {
		if r.ID == "t21" && (r.State != client.ReportSentBack || r.Open() || r.Comment != "Add a test for expiry.") {
			t.Fatalf("sent back: %+v", r)
		}
	}
}
