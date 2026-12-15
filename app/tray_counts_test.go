package main

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
)

// The tray reads the counts the sidebar and the Overview read: its badge
// is the one "needs you" number (client.NeedsYouOf), not the agents; its
// running and waiting are members (client/counts_test.go TestCountsAgree).
func TestTrayCounts(t *testing.T) {
	w, err := sample.New(false).Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	running, waiting, badge := trayCounts(w)
	if running != w.Counts.Busy() || waiting != w.Counts.NeedsYou || badge != client.NeedsYouOf(w) || badge == 0 {
		t.Fatalf("tray %d %d %d, counts %+v", running, waiting, badge, w.Counts)
	}
	if r, wt, b := trayCounts(nil); r+wt+b != 0 {
		t.Fatal("counts without a workspace")
	}
}
