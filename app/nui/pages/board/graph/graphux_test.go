package graph

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui/nuitest"
)

// The Graph's working pieces of 2026-12-10 (the owner's design): the
// "＋ New" menu, the four close items, the side card, the needs-you
// bubbles, the legend and the keys with ⌘Z.

// clickCard centres the view on a card at full size and clicks it.
func clickCard(t *testing.T, tt *ui.Tester, s0 *state, id string) {
	t.Helper()
	n := s0.L.ByID[id]
	if n == nil {
		t.Fatalf("no card %s", id)
	}
	s0.v = viewT{k: 1, tx: s0.W/2 - (n.X + n.W/2), ty: s0.H/2 - (n.Y + n.H/2)}
	s0.userView = true
	frames(tt, 3, 16*time.Millisecond)
	x, y := screen(s0, n.X+n.W/3, n.Y+n.H/2)
	tt.ClickAt(x, y)
	frames(tt, 3, 16*time.Millisecond)
}

// settle runs frames until the workspace brings a change made on the mock
// (it comes on its own goroutine: slow when the whole suite runs).
func settle(tt *ui.Tester, done func() bool) {
	for i := 0; i < 300 && !done(); i++ {
		frames(tt, 1, 16*time.Millisecond)
		time.Sleep(2 * time.Millisecond)
	}
}

func reported(s0 *state, id string) bool {
	n := s0.L.ByID[id]
	return n != nil && n.Agent != nil && n.Agent.ReportStatus != ""
}

func drafts(t *testing.T, m *client.Mock) []client.Draft {
	t.Helper()
	return mustWS(t, m).Drafts
}

func shot(t *testing.T, tt *ui.Tester, name string) {
	if dir := os.Getenv("PADDOCK_SHOTS"); dir != "" {
		frames(tt, 30, 20*time.Millisecond)
		nuitest.SavePNG(t, filepath.Join(dir, name), tt.Image())
	}
}

// 1. N opens the "＋ New" menu; typing a program and Enter adds a draft of
// it, ⌘Z takes it back; a template adds its drafts with their lines and
// roles; the ＋ at a card adds under it ("reviewer" a reviewer), the ＋ of a
// region adds in its project; New conversation starts one at once; New
// project makes a folder with a draft in it.
func TestGraphNewMenu(t *testing.T) {
	a, m, tt, s0 := newAdvisorApp(t)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if !s0.nm.open {
		t.Fatal("N opened no menu")
	}
	for _, s := range []string{"New conversation", "Blank Agent", "From template", "Single", "Lead + workers", "Executor + advisor", "Versions",
		"New project", "Open a folder…", "New empty folder…", "Clone a git URL…"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the menu: %q", s, tt.Texts())
		}
	}
	shot(t, tt, "graph-new-menu.png")
	tt.Type("codex")
	frames(tt, 2, 16*time.Millisecond)
	if !tt.HasText("Add a Codex agent") {
		t.Fatalf("typing a program offers no draft of it: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	frames(tt, 6, 16*time.Millisecond)
	ds := drafts(t, m)
	if len(ds) != 1 || ds[0].Program != "codex" || s0.nm.open {
		t.Fatalf("drafts %+v, menu open %v", ds, s0.nm.open)
	}
	if s0.selected != ds[0].ID || !tt.HasText("Duty") {
		t.Fatalf("the new draft's editor is not open (selected %q)", s0.selected)
	}
	// ⌘Z takes it back.
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2, 16*time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyZ)
	frames(tt, 6, 16*time.Millisecond)
	if ds := drafts(t, m); len(ds) != 0 {
		t.Fatalf("⌘Z left %+v", ds)
	}

	// A template: a lead and two workers under it.
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("Lead + workers"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 6, 16*time.Millisecond)
	ds = drafts(t, m)
	if len(ds) != 3 {
		t.Fatalf("template made %+v", ds)
	}
	lead := ds[0]
	for _, d := range ds[1:] {
		if d.Parent != lead.ID {
			t.Errorf("%s is not under the template's lead %s: %+v", d.Name, lead.ID, d)
		}
	}
	if !lead.MayDelegate || lead.Name != "Lead" {
		t.Errorf("the template's lead %+v", lead)
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2, 16*time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyZ)
	frames(tt, 6, 16*time.Millisecond)
	if ds := drafts(t, m); len(ds) != 0 {
		t.Fatalf("⌘Z left the template's %+v", ds)
	}

	// The ＋ at a card's bottom right: under it; "reviewer" a reviewer.
	clickCard(t, tt, s0, "a-retry")
	if s0.selected != "a-retry" {
		t.Fatalf("selected %q", s0.selected)
	}
	n := s0.L.ByID["a-retry"]
	x, y := screen(s0, n.X+n.W, n.Y+n.H)
	tt.ClickAt(x-2, y-2)
	frames(tt, 3, 16*time.Millisecond)
	if !s0.nm.open || s0.nm.at.kind != "node" || s0.nm.at.parent != "a-retry" {
		t.Fatalf("the card's ＋ opened %+v", s0.nm)
	}
	tt.Type("reviewer")
	frames(tt, 2, 16*time.Millisecond)
	tt.Key(0, ui.KeyEnter)
	frames(tt, 6, 16*time.Millisecond)
	ds = drafts(t, m)
	if len(ds) != 1 || ds[0].Parent != "a-retry" || ds[0].Role != client.DraftReviewer {
		t.Fatalf("the card's ＋ made %+v", ds)
	}
	if err := m.DeleteDraft(t.Context(), ds[0].ID); err != nil {
		t.Fatal(err)
	}
	s0.selected = ""
	frames(tt, 3, 16*time.Millisecond)

	// A region's ＋: in its project.
	var gr *Group
	for _, x := range s0.L.Groups {
		if x.Level == "region" && strings.HasPrefix(x.Key, "p:") && gr == nil {
			gr = x
		}
	}
	if gr == nil {
		t.Fatal("no project region")
	}
	region := gr.Key
	frames(tt, 30, 20*time.Millisecond) // whatever glides, ends
	s0.anim, s0.userView = nil, true
	s0.v = viewT{k: 1, tx: 60 - gr.X, ty: 160 - gr.Y}
	frames(tt, 4, 16*time.Millisecond)
	if err := tt.Click("New in " + gr.Title); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 3, 16*time.Millisecond)
	if s0.nm.at.kind != "region" {
		t.Fatalf("the region's ＋ opened %+v", s0.nm)
	}
	if err := tt.Click("Blank Agent"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 6, 16*time.Millisecond)
	ds = drafts(t, m)
	want := ""
	for _, p := range mustWS(t, m).Projects {
		if "p:"+p.ID == baseKey(region) {
			want = p.Path
		}
	}
	if len(ds) != 1 || ds[0].Parent != "" || ds[0].Dir != want {
		t.Fatalf("the region's ＋ made %+v, want in %q", ds, want)
	}
	m.DeleteDraft(t.Context(), ds[0].ID)
	s0.selected = ""
	frames(tt, 3, 16*time.Millisecond)

	// New conversation: it starts at once, and opens.
	tasks := len(mustWS(t, m).Tasks)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	shot(t, tt, "graph-new-conversation.png")
	if err := tt.Click("Start"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 6, 16*time.Millisecond)
	if got := len(mustWS(t, m).Tasks); got != tasks+1 {
		t.Fatalf("tasks %d, want %d", got, tasks+1)
	}
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") {
		t.Fatalf("not opened: %s", p)
	}
	if len(drafts(t, m)) != 0 {
		t.Fatal("New conversation made a draft")
	}
}

// New project › New empty folder: the folder is made and a draft lead
// waits in it.
func TestGraphNewProject(t *testing.T) {
	_, m, tt, s0 := newAdvisorApp(t)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("New empty folder…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	tt.Type("~/Projects/fresh")
	frames(tt, 2, 16*time.Millisecond)
	shot(t, tt, "graph-new-project.png")
	if err := tt.Click("Create"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 6, 16*time.Millisecond)
	ds := drafts(t, m)
	if len(ds) != 1 || ds[0].Dir != "/Users/demo/Projects/fresh" || ds[0].Parent != "" {
		t.Fatalf("drafts %+v", ds)
	}
	if s0.nm.open || s0.selected != ds[0].ID {
		t.Fatalf("menu open %v, selected %q", s0.nm.open, s0.selected)
	}
	// Its project's region shows.
	frames(tt, 4, 16*time.Millisecond)
	found := false
	for _, gr := range s0.L.Groups {
		found = found || gr.Level == "region" && gr.Title == "fresh"
	}
	if !found {
		t.Error("no region for the new project")
	}
}

// 2. Every agent menu ends with the four close items, in their order: Stop
// this turn, Put to sleep (Wake when asleep), Archive, Delete…. Put to
// sleep keeps the conversation; Wake brings the agent back.
func TestGraphCloseItems(t *testing.T) {
	_, m, tt, s0 := newAdvisorApp(t)
	order := func(menu []string, want ...string) {
		t.Helper()
		last := -1
		for _, w := range want {
			i := slices.Index(menu, w)
			if i < 0 || i < last {
				t.Fatalf("%q out of order or missing in %q", w, menu)
			}
			last = i
		}
		if i := slices.Index(menu, "Delete…"); i != len(menu)-1 {
			t.Errorf("Delete… is not last: %q", menu)
		}
		for _, old := range []string{"Dismiss", "Stop", "Resume", "Close all idle"} {
			if slices.Contains(menu, old) {
				t.Errorf("the old %q is still in %q", old, menu)
			}
		}
	}
	rightClickCard(t, tt, s0, "a-lead-solo")
	order(tt.Menu(), "Stop this turn", "Put to sleep", "Archive", "Delete…")
	shot(t, tt, "graph-close-items.png")
	if err := tt.ChooseMenuItem("Put to sleep"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 4, 16*time.Millisecond)
	if a := agentOf(t, m, "a-lead-solo"); !a.Asleep || a.Status != client.StatusStopped {
		t.Fatalf("not asleep: %+v", a)
	}
	rightClickCard(t, tt, s0, "a-lead-solo")
	menu := tt.Menu()
	order(menu, "Stop this turn", "Wake", "Archive", "Delete…")
	if slices.Contains(menu, "Put to sleep") {
		t.Errorf("an asleep agent has Put to sleep: %q", menu)
	}
	if err := tt.ChooseMenuItem("Wake"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 4, 16*time.Millisecond)
	if a := agentOf(t, m, "a-lead-solo"); a.Asleep || a.Status != client.StatusRunning {
		t.Fatalf("not awake: %+v", a)
	}
	// A turn at work stops; its program goes on.
	rightClickCard(t, tt, s0, "a-pv-claude")
	order(tt.Menu(), "Stop this turn", "Put to sleep", "Archive", "Delete…")
	if err := tt.ChooseMenuItem("Stop this turn"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 4, 16*time.Millisecond)
	if a := agentOf(t, m, "a-pv-claude"); a.Status != client.StatusIdle || a.Asleep {
		t.Fatalf("after Stop this turn: %+v", a)
	}
}

// 3. A click shows the side card: what it does now, its last report, its
// deliverables, its branch, and what waits for the person, approved
// there; "Send it a line" sends the agent a message.
func TestGraphSideCard(t *testing.T) {
	a, m, tt, s0 := newAdvisorApp(t)
	m.SetReport("a-pv-agy", "done", "Variant B is ready for review", &client.MemberMerge{State: client.MergeMerged, Branch: "paddock/pricing-b", IntoBranch: "paddock/pricing"})
	settle(tt, func() bool { return reported(s0, "a-pv-agy") })
	clickCard(t, tt, s0, "a-pv-agy")
	if s0.selected != "a-pv-agy" {
		t.Fatalf("selected %q", s0.selected)
	}
	for _, s := range []string{"Now", "Last report", "Done", "Variant B is ready for review", "Deliverables", "Pricing variant B",
		"Merged into paddock/pricing", "Open conversation"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q on the side card: %q", s, tt.Texts())
		}
	}
	if _, ok := tt.Access("Send it a line"); !ok {
		t.Fatal("no Send it a line")
	}
	if p := a.Router.Path(); p != "/board" {
		t.Fatalf("a click opened %s", p)
	}
	shot(t, tt, "graph-side-card.png")

	// What waits: approved right there.
	clickCard(t, tt, s0, "a-frontend")
	if !tt.HasText("Needs you") || !tt.HasText("npm install @simplewebauthn/browser@13") {
		t.Fatalf("no approvals on the side card: %q", tt.Texts())
	}
	shot(t, tt, "graph-side-card-approve.png")
	n := len(mustWS(t, m).Approvals)
	if err := tt.Click("Approve"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 4, 16*time.Millisecond)
	if got := len(mustWS(t, m).Approvals); got != n-1 {
		t.Fatalf("approvals %d after Approve, want %d", got, n-1)
	}

	// A line, without opening the conversation.
	if err := tt.Click("Send it a line"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Use the shared button styles")
	tt.Key(0, ui.KeyEnter)
	frames(tt, 4, 16*time.Millisecond)
	d, err := m.Session(t.Context(), "a-frontend")
	if err != nil {
		t.Fatal(err)
	}
	sent := false
	for _, it := range d.Items {
		sent = sent || strings.Contains(it.Text, "Use the shared button styles")
	}
	for _, q := range d.Queue {
		sent = sent || strings.Contains(q.Text, "Use the shared button styles")
	}
	if !sent {
		t.Fatal("the line was not sent")
	}
	if p := a.Router.Path(); p != "/board" || s0.line != "" {
		t.Fatalf("after sending: at %s, line %q", p, s0.line)
	}
}

// 4. What needs the person shows on its card: "Approve?", "Blocked",
// "Conflict"; the bubble opens the side card at it.
func TestGraphNeedsBubble(t *testing.T) {
	_, m, tt, s0 := newAdvisorApp(t)
	m.SetReport("a-pv-kimi", "blocked", "The pricing API key is missing", nil)
	m.SetReport("a-lead-solo", "done", "", &client.MemberMerge{State: client.MergeWaiting, Branch: "paddock/solo", IntoBranch: "paddock/passkey", Conflicts: []string{"web/login.tsx"}})
	settle(tt, func() bool { return reported(s0, "a-pv-kimi") && reported(s0, "a-lead-solo") })
	for _, id := range []string{"a-pv-kimi", "a-lead-solo", "a-frontend"} {
		n := s0.L.ByID[id]
		s0.v = viewT{k: 1, tx: s0.W/2 - (n.X + n.W/2), ty: s0.H/2 - (n.Y + n.H/2)}
		s0.userView = true
		frames(tt, 3, 16*time.Millisecond)
		want := map[string]string{"a-pv-kimi": "Blocked", "a-lead-solo": "Conflict", "a-frontend": "Approve?"}[id]
		if !tt.HasText(want) {
			t.Fatalf("no %q bubble on %s: %q", want, id, tt.Texts())
		}
	}
	shot(t, tt, "graph-needs-bubble.png")
	r, _ := tt.Find("Approve?")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 3, 16*time.Millisecond)
	if s0.selected == "" || s0.cardAt != "approve" || !tt.HasText("Needs you") {
		t.Fatalf("the bubble opened %q at %q", s0.selected, s0.cardAt)
	}
}

// 5. The legend: "?" at the bottom right.
func TestGraphLegend(t *testing.T) {
	_, _, tt, s0 := newAdvisorApp(t)
	if err := tt.Click("Legend"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	if !s0.legend {
		t.Fatal("no legend")
	}
	for _, s := range []string{"Working", "Needs you: an approval, a question, a block", "Error", "Idle",
		"Asleep: its program is stopped; a message or Wake brings it back", "Draft: set up, not launched",
		"Lead: hands out the work", "Advisor: reads and advises", "Reviewer: reviews before the work is done",
		"A command running in the background", "A sub-agent its program runs", "Finished ones, folded",
		"Works under: reports to the card it comes from", "Its last report: done, or blocked and failed", "Deliverables",
		"Its branch: merged, or waiting to be merged"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the legend: %q", s, tt.Texts())
		}
	}
	shot(t, tt, "graph-legend.png")
	tt.Key(0, ui.KeyEscape)
	frames(tt, 3, 16*time.Millisecond)
	if s0.legend {
		t.Fatal("Escape left the legend open")
	}
}

// 6. Keys: Space the side card, Delete a draft (⌘Z brings it back) or an
// agent to sleep (asked first), Escape; nothing reorders while a card is
// open or for a moment after an edit.
func TestGraphKeys(t *testing.T) {
	_, m, tt, s0 := newAdvisorApp(t)
	tt.Key(0, ui.KeySpace)
	frames(tt, 3, 16*time.Millisecond)
	if s0.selected == "" {
		t.Fatal("Space showed no side card")
	}
	first := s0.selected
	tt.Key(0, ui.KeySpace)
	frames(tt, 3, 16*time.Millisecond)
	if s0.selected != "" {
		t.Fatalf("Space left %q", s0.selected)
	}
	tt.Key(0, ui.KeySpace)
	frames(tt, 3, 16*time.Millisecond)
	if s0.selected != first {
		t.Fatalf("Space again showed %q, not %q", s0.selected, first)
	}

	// Delete a draft, ⌘Z.
	d, err := m.PutDraft(t.Context(), client.Draft{Name: "Docs", Parent: "a-retry", Program: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	settle(tt, func() bool { return s0.L.ByID[d.ID] != nil })
	s0.selected = d.ID
	frames(tt, 3, 16*time.Millisecond)
	tt.Key(0, ui.KeyDelete)
	frames(tt, 4, 16*time.Millisecond)
	if ds := drafts(t, m); len(ds) != 0 {
		t.Fatalf("Delete left %+v", ds)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	frames(tt, 6, 16*time.Millisecond)
	if ds := drafts(t, m); len(ds) != 1 || ds[0].Name != "Docs" || ds[0].Parent != "a-retry" {
		t.Fatalf("⌘Z brought back %+v", ds)
	}

	// Delete on an agent asks, then puts it to sleep.
	s0.selected = "a-lead-solo"
	frames(tt, 3, 16*time.Millisecond)
	tt.Key(0, ui.KeyDelete)
	frames(tt, 3, 16*time.Millisecond)
	if !s0.sleep.open || agentOf(t, m, "a-lead-solo").Asleep {
		t.Fatalf("Delete did not ask first (open %v)", s0.sleep.open)
	}
	if err := tt.Click("Put to sleep"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 4, 16*time.Millisecond)
	if !agentOf(t, m, "a-lead-solo").Asleep {
		t.Fatal("not asleep")
	}

	// Nothing reorders while the side card is open, nor just after an edit.
	s0.reorderDue = tt.Now().Add(-time.Second)
	frames(tt, 2, 16*time.Millisecond)
	if s0.reorderDue.IsZero() {
		t.Fatal("reordered under the side card")
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2, 16*time.Millisecond)
	if s0.selected != "" {
		t.Fatalf("Escape left %q", s0.selected)
	}
	s0.editAt, s0.lastInput = tt.Now(), time.Time{}
	s0.reorderDue = tt.Now().Add(-time.Second)
	frames(tt, 2, 16*time.Millisecond)
	if s0.reorderDue.IsZero() {
		t.Fatal("reordered right after an edit")
	}
	tt.Advance(editHold + 2*time.Second)
	frames(tt, 3, 16*time.Millisecond)
	if !s0.reorderDue.IsZero() {
		t.Fatal("the order is held after the edit's moment")
	}
}
