package board

import (
	"context"
	"fmt"
	"testing"
	"time"

	"paddock/app/client"
)

// One fixture (the sample): the top bar's pills say the tray's numbers
// (tray_counts_test.go): running from Workspace.Counts, "need you" the
// one number (client.NeedsYouOf); and the Overview's column counts
// (boardColsWidget) are the board's own columns.
func TestBoardCountsAgree(t *testing.T) {
	m, tt := boardApp(t, "en", "columns", 1440)
	w, _ := m.Workspace(context.Background())
	c := w.Counts
	for _, want := range []string{fmt.Sprintf("%d running", c.Busy()), fmt.Sprintf("%d need you", client.NeedsYouOf(w))} {
		if !hasText(tt, want) {
			t.Errorf("top bar: no %q (counts %+v) in %q", want, c, tt.Texts())
		}
	}
	now := time.Now()
	board := map[string]int{}
	for _, s := range boardTasks(w, w.Agents, now) {
		board[s.Phase]++
	}
	overview := map[string]int{}
	for _, tk := range w.Tasks {
		overview[client.BoardSummary(w, tk, now).Phase]++
	}
	for _, ph := range []string{client.PhaseNeeds, client.PhaseWorking, client.PhaseAccept, client.PhaseFinished} {
		if board[ph] != overview[ph] {
			t.Errorf("%s: board %d, Overview %d", ph, board[ph], overview[ph])
		}
	}
	if hdr := fmt.Sprint(board[client.PhaseNeeds]); !hasText(tt, hdr) {
		t.Errorf("Needs you column count %s not shown", hdr)
	}
}
