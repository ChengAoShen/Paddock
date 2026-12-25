package board

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// Three columns (0.0.23, no acceptance): a task with a triage item is
// under Needs you; a done task goes straight to Finished, with its report.
func TestColumnsByTask(t *testing.T) {
	_, m, tt := boardAppAt(t, "en", "/board?view=columns", 1440)
	nuitest.Want(t, tt, "Needs you", "In progress", "Finished",
		"Approval · Remove the old login fixtures", "Blocked · Pricing page: three variants, pick the best",
		"Passkey sign-in for the web app", "Today ")
	nuitest.Gone(t, tt, "Queued & idle", "To accept", "Send back to its lead", "Undo accept")
	w := workspace(t, m)
	finished := 0
	for _, task := range w.Tasks {
		s := client.BoardSummary(w, task, time.Now())
		if task.ID == "t-flaky" && s.Phase != client.PhaseFinished {
			t.Fatalf("the done task is in %q", s.Phase)
		}
		if s.Phase == client.PhaseFinished {
			finished++
		}
	}
	// The header counts every finished task; the fold line says the same.
	nuitest.Click(t, tt, fmt.Sprintf("Show %d finished", finished))
	nuitest.Want(t, tt, "Fix the flaky quota polling test", "mutex")
}

// The timeline: teams under summary rows (the title and a deadline; the
// time worked and the cost only in the tooltip), marks for delegations and
// reports, the jumps in the toolbar.
func TestTimelineStates(t *testing.T) {
	a, _, tt := boardAppAt(t, "en", "/board?view=timeline", 1440)
	nuitest.Want(t, tt, "Last 2 hours", "Due ", "Today", "This week", "Delegated")
	nuitest.Gone(t, tt, "Worked ", "waited for you")
	nuitest.Click(t, tt, "This week")
	if r := stateOf(a).tl.rng.Peek(); r != "week" {
		t.Fatalf("range %q", r)
	}
}

// Pictures of the three views, to compare with the last version's.
func TestBoardShotsZh(t *testing.T) {
	dir := os.Getenv("BOARD_SHOTS")
	if dir == "" {
		t.Skip("BOARD_SHOTS not set")
	}
	for _, width := range []float32{1440, 1000} {
		for _, v := range []string{"graph", "columns", "timeline"} {
			_, _, tt := boardAppAt(t, "zh", "/board?view="+v, width)
			if v == "columns" {
				_ = tt.Click(nui.T("Show {0} finished", 2))
			}
			steps(tt, 100)
			nuitest.Shot(t, tt, dir, fmt.Sprintf("board-%s-zh-%.0f", v, width))
			if v == "graph" && width == 1440 {
				nuitest.Click(t, tt, nui.T("Layout"))
				nuitest.Shot(t, tt, dir, "board-layout-zh")
			}
			if v == "graph" && width == 1000 {
				nuitest.Click(t, tt, nui.T("Approvals and team messages"), nui.T("Team messages"))
				steps(tt, 30)
				nuitest.Shot(t, tt, dir, "board-drawer-zh")
			}
		}
	}
}

// The sidebar's "needs you" badge opens the board with its approvals
// panel open, on its approvals tab: there is no list page of its own.
func TestSidebarOpensAttentionQueue(t *testing.T) {
	a, m, tt := boardAppAt(t, "en", "/board?view=columns", 1440)
	st := stateOf(a)
	st.tab.Set("messages")
	st.folded.Set(true)
	nuitest.Settle(tt)
	nuitest.Click(t, tt, nui.T("Needs your attention · {0}", client.NeedsYouOf(workspace(t, m)))) // reviews are not needs you
	if p := a.Router.Path(); p != "/board" {
		t.Fatalf("path %q", p)
	}
	if st.tab.Peek() != "approvals" || st.folded.Peek() {
		t.Fatalf("approvals panel not open: tab %q folded %v", st.tab.Peek(), st.folded.Peek())
	}
	nuitest.Want(t, tt, "Allow once")
}

// A timeline row names a team's lead after the team, and keeps a named agent's name.
func TestTimelineRowName(t *testing.T) {
	w := &client.Workspace{Tasks: []client.Task{{ID: "t1", Title: "conv 7"}}}
	if n := rowName(w, client.Agent{Name: "lead", Role: client.RoleLead, TaskID: "t1"}); n != "conv 7" {
		t.Errorf("lead: %q", n)
	}
	if n := rowName(w, client.Agent{Name: "calc", Role: client.Role("worker"), TaskID: "t1"}); n != "calc" {
		t.Errorf("worker: %q", n)
	}
}

// The Finished header counts every finished task, with today's beneath,
// whatever the clock says (a task that ended yesterday is counted, not today).
func TestFinishedCountsAllAndToday(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.Local)
	list := []client.TaskSummary{
		{Ended: now.Add(-time.Hour)},
		{Ended: now.Add(-20 * time.Hour)},
		{Ended: now.Add(-50 * time.Hour)},
	}
	if got := finishedToday(list, now); got != 1 {
		t.Errorf("today: %d", got)
	}
}

// Every card has the fixed "Its task" line, and a card's deliverables count,
// in any column, opens the deliverables page at that task's.
func TestColumnCardsTaskLineAndDeliverables(t *testing.T) {
	a, m, tt := boardAppAt(t, "en", "/board?view=columns", 1440)
	w := workspace(t, m)
	fin := 0
	for _, task := range w.Tasks {
		if client.BoardSummary(w, task, time.Now()).Phase == client.PhaseFinished {
			fin++
		}
	}
	nuitest.Click(t, tt, fmt.Sprintf("Show %d finished", fin))
	cards := 0
	for _, task := range w.Tasks {
		s := client.Summarize(w, task, time.Now())
		if tt.HasText(task.Title) {
			cards++
		}
		if s.Deliverables > 0 {
			nuitest.Want(t, tt, nui.T("{0} deliverables", s.Deliverables))
		}
	}
	if n := count(tt, func(s string) bool { return strings.HasPrefix(s, "Its task") }); n == 0 || n < cards-1 {
		t.Errorf("%d cards, %d Its task lines", cards, n)
	}
	pill := ""
	count(tt, func(s string) bool {
		if strings.HasSuffix(s, " deliverables") && s != "Open its deliverables" {
			pill = s
		}
		return false
	})
	nuitest.Click(t, tt, pill)
	if got := a.Router.Path() + "?task=" + a.Router.Query("task"); !strings.HasPrefix(got, "/deliverables?task=t") {
		t.Errorf("the count opened %q", got)
	}
}

// A refresh keeps a card, its open menu and the scroll of the columns, and
// makes nothing anew.
func TestColumnsKeepOverRefresh(t *testing.T) {
	a, _, tt := boardAppAt(t, "en", "/board?view=columns", 1440)
	if err := tt.RightClick("Passkey sign-in for the web app"); err != nil {
		t.Fatal(err)
	}
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Rename…")
	made := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Rename…")
	if n := tt.Stats().Made - made; n != 0 {
		t.Errorf("a refresh that changes nothing made %d nodes", n)
	}
}
