package graph

import (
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

func reported(g *gview, id string) bool {
	n := g.s.lay.Peek().ByID[id]
	return n != nil && n.Agent != nil && n.Agent.ReportStatus != ""
}

// 1. N opens the "＋ New" menu; typing a program and Enter adds a draft of
// it, ⌘Z takes it back; a template adds its drafts with their lines and
// roles; the ＋ at a card adds under it ("reviewer" a reviewer), the ＋ of a
// region adds in its project; New task starts one at once; New
// project makes a folder with a draft in it.
func TestGraphNewMenu(t *testing.T) {
	a, m, tt, g := newAdvisorApp(t)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if !g.newMenuOpen() {
		t.Fatal("N opened no menu")
	}
	for _, s := range []string{"New task", "Blank Agent", "From template", "Single", "Lead + workers", "Executor + advisor", "Versions",
		"New project", "Open a folder…", "New empty folder…", "Clone a git URL…"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the menu: %q", s, tt.Texts())
		}
	}
	tt.Type("codex")
	frames(tt, 2, 16*time.Millisecond)
	if !tt.HasText("Add a Codex agent") {
		t.Fatalf("typing a program offers no draft of it: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	frames(tt, 6, 16*time.Millisecond)
	ds := drafts(t, m)
	if len(ds) != 1 || ds[0].Program != "codex" || g.newMenuOpen() {
		t.Fatalf("drafts %+v, menu open %v", ds, g.newMenuOpen())
	}
	if g.s.selected.Peek() != ds[0].ID || !tt.HasText("Duty") {
		t.Fatalf("the new draft's editor is not open (selected %q)", g.s.selected.Peek())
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
	clickCard(t, tt, g, "a-retry")
	if g.s.selected.Peek() != "a-retry" {
		t.Fatalf("selected %q", g.s.selected.Peek())
	}
	nuitest.Click(t, tt, "Add under Coordinator")
	if !g.newMenuOpen() {
		t.Fatal("the card's ＋ opened no menu")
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
	g.s.selected.Set("")
	frames(tt, 3, 16*time.Millisecond)

	// A region's ＋: in its project.
	var gr *Group
	for _, x := range g.s.lay.Peek().Groups {
		if x.Level == "region" && strings.HasPrefix(x.Key, "p:") && gr == nil {
			gr = x
		}
	}
	if gr == nil {
		t.Fatal("no project region")
	}
	region := gr.Key
	g.look(tt, viewT{k: 1, tx: 60 - gr.X, ty: 160 - gr.Y})
	nuitest.Click(t, tt, "New in "+gr.Title)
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
	g.s.selected.Set("")
	frames(tt, 3, 16*time.Millisecond)

	// New task: it starts at once, and opens.
	tasks := len(mustWS(t, m).Tasks)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("New task"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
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
		t.Fatal("New task made a draft")
	}
}

// New project › New empty folder: the folder is made and a draft lead
// waits in it.
func TestGraphNewProject(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
	tt.Key(0, ui.KeyN)
	frames(tt, 3, 16*time.Millisecond)
	if err := tt.Click("New empty folder…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	tt.Type("~/Projects/fresh")
	frames(tt, 2, 16*time.Millisecond)
	if err := tt.Click("Create"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 6, 16*time.Millisecond)
	ds := drafts(t, m)
	if len(ds) != 1 || ds[0].Dir != "/Users/demo/Projects/fresh" || ds[0].Parent != "" {
		t.Fatalf("drafts %+v", ds)
	}
	if g.newMenuOpen() || g.s.selected.Peek() != ds[0].ID {
		t.Fatalf("menu open %v, selected %q", g.newMenuOpen(), g.s.selected.Peek())
	}
	// Its project's region shows.
	frames(tt, 4, 16*time.Millisecond)
	found := false
	for _, gr := range g.s.lay.Peek().Groups {
		found = found || gr.Level == "region" && gr.Title == "fresh"
	}
	if !found {
		t.Error("no region for the new project")
	}
}

// 2. Every agent menu ends with the close items, in their order: Stop this
// turn, Archive, Delete…. No Put to sleep or Wake: the Hub puts idle agents
// to sleep, and a message brings them back.
func TestGraphCloseItems(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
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
	rightClickCard(t, tt, g, "a-lead-solo")
	items := menu(tt)
	order(items, "Stop this turn", "Archive", "Delete…")
	for _, gone := range []string{"Put to sleep", "Wake"} {
		if slices.Contains(items, gone) {
			t.Errorf("%q is back: the Hub sleeps idle agents, a message wakes them: %q", gone, items)
		}
	}
	tt.Key(0, ui.KeyEscape)
	// A turn at work stops; its program goes on.
	rightClickCard(t, tt, g, "a-pv-claude")
	order(menu(tt), "Stop this turn", "Archive", "Delete…")
	choose(t, tt, "Stop this turn")
	frames(tt, 4, 16*time.Millisecond)
	if a := agentOf(t, m, "a-pv-claude"); a.Status != client.StatusIdle || a.Asleep {
		t.Fatalf("after Stop this turn: %+v", a)
	}
}

// 3. A click shows the side card: what it does now, its last report, its
// deliverables, its branch, and what waits for the person, approved
// there; "Send it a line" sends the agent a message.
func TestGraphSideCard(t *testing.T) {
	a, m, tt, g := newAdvisorApp(t)
	m.SetReport("a-pv-agy", "done", "Variant B is ready for review", &client.MemberMerge{State: client.MergeMerged, Branch: "paddock/pricing-b", IntoBranch: "paddock/pricing"})
	settle(tt, func() bool { return reported(g, "a-pv-agy") })
	clickCard(t, tt, g, "a-pv-agy")
	if g.s.selected.Peek() != "a-pv-agy" {
		t.Fatalf("selected %q", g.s.selected.Peek())
	}
	for _, s := range []string{"Now", "Last report", "Done", "Variant B is ready for review", "Deliverables", "Pricing variant B",
		"Merged into paddock/pricing", "Open conversation"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q on the side card: %q", s, tt.Texts())
		}
	}
	if _, ok := tt.AccessNamed("Send it a line"); !ok {
		t.Fatal("no Send it a line")
	}
	if p := a.Router.Path(); p != "/board" {
		t.Fatalf("a click opened %s", p)
	}

	// What waits: approved right there.
	clickCard(t, tt, g, "a-frontend")
	nuitest.Want(t, tt, "Needs you", "npm install @simplewebauthn/browser@13")
	n := len(mustWS(t, m).Approvals)
	nuitest.Click(t, tt, "Allow once")
	frames(tt, 4, 16*time.Millisecond)
	if got := len(mustWS(t, m).Approvals); got != n-1 {
		t.Fatalf("approvals %d after Allow once, want %d", got, n-1)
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
	if p := a.Router.Path(); p != "/board" || g.s.line.Peek() != "" {
		t.Fatalf("after sending: at %s, line %q", p, g.s.line.Peek())
	}
}

// The graph opens a conversation directly from a blocked session's bubble.
func TestGraphNeedsBubble(t *testing.T) {
	app, m, tt, g := newAdvisorApp(t)
	id := "a-pv-kimi"
	m.SetReport(id, "blocked", "The pricing API key is missing", nil)
	settle(tt, func() bool { return len(client.AttentionForSession(app.Workspace(), id)) > 0 })
	centre(t, tt, g, id, 1)
	if err := tt.Click("Blocked"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	if path := app.Router.Path(); path != "/session/"+id {
		t.Fatalf("blocked bubble opened %q", path)
	}
}

// 5. The legend: "?" at the bottom right.
func TestGraphLegend(t *testing.T) {
	_, _, tt, g := newAdvisorApp(t)
	if err := tt.Click("Legend"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3, 16*time.Millisecond)
	if !g.legend.Peek() {
		t.Fatal("no legend")
	}
	for _, s := range []string{"Working", "Needs you: an approval, a question, a block", "Stopped with an error", "Idle",
		"Draft: set up, not launched",
		"Lead: hands out the work", "Advisor: reads and advises", "Reviewer: reviews before the work is done",
		"A command running in the background", "A sub-agent its program runs", "Finished ones, folded",
		"Works under: reports to the card it comes from", "Its last report: done, or blocked and failed", "Deliverables",
		"Its branch: merged, or waiting to be merged"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q in the legend: %q", s, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 3, 16*time.Millisecond)
	if g.legend.Peek() {
		t.Fatal("Escape left the legend open")
	}
}

// 6. Keys: Space the side card, Delete a draft (⌘Z brings it back) or an
// agent to sleep (asked first), Escape; nothing reorders while a card is
// open or for a moment after an edit.
func TestGraphKeys(t *testing.T) {
	_, m, tt, g := newAdvisorApp(t)
	tt.Key(0, ui.KeySpace)
	frames(tt, 3, 16*time.Millisecond)
	if g.s.selected.Peek() == "" {
		t.Fatal("Space showed no side card")
	}
	first := g.s.selected.Peek()
	tt.Key(0, ui.KeySpace)
	frames(tt, 3, 16*time.Millisecond)
	if g.s.selected.Peek() != "" {
		t.Fatalf("Space left %q", g.s.selected.Peek())
	}
	tt.Key(0, ui.KeySpace)
	frames(tt, 3, 16*time.Millisecond)
	if g.s.selected.Peek() != first {
		t.Fatalf("Space again showed %q, not %q", g.s.selected.Peek(), first)
	}

	// Delete a draft, ⌘Z.
	d, err := m.PutDraft(t.Context(), client.Draft{Name: "Docs", Parent: "a-retry", Program: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	settle(tt, func() bool { return g.s.lay.Peek().ByID[d.ID] != nil })
	g.s.selected.Set(d.ID)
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

	// Delete on an agent does nothing: the Hub puts idle agents to sleep
	// on its own, and a message brings them back.
	g.s.selected.Set("a-lead-solo")
	frames(tt, 3, 16*time.Millisecond)
	tt.Key(0, ui.KeyDelete)
	frames(tt, 3, 16*time.Millisecond)
	if agentOf(t, m, "a-lead-solo").Asleep {
		t.Fatal("Delete put it to sleep")
	}

	// Nothing reorders while the side card is open, nor just after an edit.
	due := func() bool { return !g.s.reorderDue.IsZero() }
	g.reorderIn(time.Millisecond)
	frames(tt, 2, 16*time.Millisecond)
	if !due() {
		t.Fatal("reordered under the side card")
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2, 16*time.Millisecond)
	if g.s.selected.Peek() != "" {
		t.Fatalf("Escape left %q", g.s.selected.Peek())
	}
	g.s.editAt, g.s.lastInput = tt.Now(), time.Time{}
	g.reorderIn(time.Millisecond)
	frames(tt, 2, 16*time.Millisecond)
	if !due() {
		t.Fatal("reordered right after an edit")
	}
	tt.Advance(editHold + 2*time.Second)
	if due() {
		t.Fatal("the order is held after the edit's moment")
	}
}
