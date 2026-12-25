package board

import (
	"fmt"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui/nuitest"
)

// The column's head counts its tasks; the top bar counts nothing (the
// sidebar's badge and the cards do).
func TestBoardCountsAgree(t *testing.T) {
	_, m, tt := boardAppAt(t, "en", "/board?view=columns", 1440)
	w := workspace(t, m)
	needs := 0
	for _, s := range boardTasks(w, w.Agents, time.Now()) {
		if s.Phase == client.PhaseNeeds {
			needs++
		}
	}
	nuitest.Want(t, tt, fmt.Sprint(needs))
	nuitest.Gone(t, tt, fmt.Sprintf("%d running", w.Counts.Busy()), fmt.Sprintf("%d need you", client.NeedsYouOf(w)))
}
