package board

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func boardApp(t *testing.T, lang, view string, w int) (*sample.Mock, *ui.Tester) {
	t.Helper()
	_, m, tt := boardAppAt(t, lang, "/board?view="+view, w)
	return m, tt
}

// boardAppAt is boardApp at any route, with its App.
func boardAppAt(t *testing.T, lang, start string, w int) (*nui.App, *sample.Mock, *ui.Tester) {
	t.Helper()
	client.SetLanguage(lang, lang == "en")
	nui.SetLang(lang)
	t.Cleanup(func() { client.SetLanguage("en", true); nui.SetLang("en") })
	m := sample.New(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	if lang != "en" {
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	}
	tt := ui.NewTester(a.View, w, 1600)
	for range 5 {
		tt.Frame()
	}
	return a, m, tt
}

func hasText(tt *ui.Tester, sub string) bool {
	for _, s := range tt.Texts() {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// shot saves a picture when BOARD_SHOTS names a folder.
func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("BOARD_SHOTS")
	if dir == "" {
		return
	}
	tt.SetScale(2)
	tt.Frame()
	nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
	tt.SetScale(1)
	tt.Frame()
}

// Three columns (0.0.23, no acceptance): a task with a triage item is
// under Needs you; a done task goes straight to Finished, with its report.
func TestColumnsByTask(t *testing.T) {
	m, tt := boardApp(t, "en", "columns", 1440)
	for _, want := range []string{"Needs you", "In progress", "Finished",
		"Approval · Remove the old login fixtures", "Blocked · Pricing page: three variants, pick the best",
		"Passkey sign-in for the web app", "Today "} {
		if !hasText(tt, want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"Queued & idle", "To accept", "Send back to its lead", "Undo accept"} {
		if hasText(tt, gone) {
			t.Fatalf("%q is still there", gone)
		}
	}
	w, _ := m.Workspace(context.Background())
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
	if err := tt.Click(fmt.Sprintf("Show %d finished", finished)); err != nil {
		t.Fatalf("%v %q", err, tt.Texts())
	}
	tt.Frame()
	if !hasText(tt, "Fix the flaky quota polling test") || !hasText(tt, "mutex") {
		t.Fatalf("Finished does not show the done task with its report: %q", tt.Texts())
	}
}

// The timeline: teams under summary rows (the title and a deadline; the
// time worked and the cost only in the tooltip), the last 2 hours by
// default, marks for delegations and reports, Today and This week.
func TestTimelineStates(t *testing.T) {
	_, tt := boardApp(t, "en", "timeline", 1440)
	for _, want := range []string{"Last 2 hours", "Due ", "Today", "This week"} {
		if !hasText(tt, want) {
			t.Fatalf("no %q in %q", want, tt.Texts())
		}
	}
	for _, not := range []string{"Worked ", "waited for you"} {
		if hasText(tt, not) {
			t.Fatalf("%q in the rows: %q", not, tt.Texts())
		}
	}
	if err := tt.Click("This week"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasText(tt, "This week") {
		t.Fatal("range did not switch")
	}
}

func TestBoardShotsZh(t *testing.T) {
	for _, width := range []int{1440, 1000} {
		for _, v := range []string{"graph", "columns", "timeline"} {
			_, tt := boardApp(t, "zh", v, width)
			if v == "columns" {
				_ = tt.Click(nui.T("Show {0} finished", 1))
				tt.Frame()
			}
			shot(t, tt, fmt.Sprintf("board-%s-zh-%d.png", v, width))
		}
	}
}

// The sidebar's "needs you" badge opens the board with its approvals
// panel open, on its approvals tab: there is no list page of its own.
func TestSidebarOpensAttentionQueue(t *testing.T) {
	a, m, tt := boardAppAt(t, "en", "/board?view=columns", 1440)
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st := pageStateOf(a).st
	st.tab, st.folded = "messages", true
	count := client.NeedsYouOf(w) // reviews are not needs you
	if err := tt.Click(nui.T("Needs your attention · {0}", count)); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	if p := a.Router.Path(); p != "/board?view=columns" && p != "/board" {
		t.Fatalf("path %q", p)
	}
	if st.tab != "approvals" || st.folded {
		t.Fatalf("approvals panel not open: tab %q folded %v", st.tab, st.folded)
	}
	if !hasText(tt, "Allow once") {
		t.Fatalf("no approval card in the panel: %q", tt.Texts())
	}
}

func TestTimelineRangeLabelsAgree(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		t.Run(lang, func(t *testing.T) {
			_, tt := boardApp(t, lang, "timeline", 1000)
			// 自动 by default: the toolbar's choice and the ruler's corner agree.
			label, oldLabel := nui.T("Auto"), nui.T("2 hours")
			count := 0
			for _, word := range tt.Texts() {
				if word == oldLabel {
					t.Fatalf("found the old range label %q", word)
				}
				if word == label {
					count++
				}
			}
			if count < 2 {
				t.Fatalf("want %q on the button and ruler, got %d occurrences", label, count)
			}
		})
	}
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
	w, _ := m.Workspace(context.Background())
	fin := 0
	for _, task := range w.Tasks {
		if client.BoardSummary(w, task, time.Now()).Phase == client.PhaseFinished {
			fin++
		}
	}
	_ = tt.Click(fmt.Sprintf("Show %d finished", fin))
	tt.Frame()
	cards := 0
	for _, task := range w.Tasks {
		s := client.Summarize(w, task, time.Now())
		if hasText(tt, task.Title) {
			cards++
		}
		if s.Deliverables > 0 && !hasText(tt, nui.T("{0} deliverables", s.Deliverables)) {
			t.Errorf("%s: no count of its %d deliverables", task.Title, s.Deliverables)
		}
	}
	n := 0
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Its task") {
			n++
		}
	}
	if n == 0 || n < cards-1 {
		t.Errorf("%d cards, %d Its task lines", cards, n)
	}
	var pill string
	for _, s := range tt.Texts() {
		if strings.HasSuffix(s, " deliverables") && s != "Open its deliverables" {
			pill = s
			break
		}
	}
	if pill == "" {
		t.Fatalf("no deliverables count on any card: %q", tt.Texts())
	}
	if err := tt.Click(pill); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.Router.Path() + "?task=" + a.Router.Query("task"); !strings.HasPrefix(got, "/deliverables?task=t") {
		t.Errorf("the count opened %q", got)
	}
}
