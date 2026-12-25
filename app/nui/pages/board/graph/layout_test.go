package graph

import (
	"context"
	"fmt"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
)

func mockWorkspace(t testing.TB, agents string) *client.Workspace {
	t.Helper()
	if agents != "" {
		t.Setenv("PADDOCK_MOCK_AGENTS", agents)
	}
	client.SetLanguage("en", true)
	m := sample.New(false)
	t.Cleanup(func() { m.Close() })
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func defaultPrefs() Prefs {
	return Prefs{GroupBy: ByProject, Sort: SortAttention, Dir: "lr", Spacing: "compact", Base: "auto", Fold: map[string]bool{}, Pos: map[GroupBy]map[string]Offset{}}
}

func overlaps(L *Layout) []string {
	var bad []string
	for i, a := range L.Nodes {
		for _, b := range L.Nodes[i+1:] {
			if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
				bad = append(bad, fmt.Sprintf("%s %v ∩ %s %v", a.ID, [4]float32{a.X, a.Y, a.W, a.H}, b.ID, [4]float32{b.X, b.Y, b.W, b.H}))
			}
		}
	}
	return bad
}

func TestLayoutNoOverlaps(t *testing.T) {
	for _, n := range []string{"", "150"} {
		w := mockWorkspace(t, n)
		for _, gb := range GroupBys {
			for _, dir := range []Dir{"lr", "tb"} {
				for _, sp := range []Spacing{"compact", "spacious"} {
					for _, base := range []FoldBase{"auto", "open", "closed"} {
						pr := defaultPrefs()
						pr.GroupBy, pr.Dir, pr.Spacing, pr.Base = gb, dir, sp, base
						L := Compute(InputFrom(w, pr, nil, nil, nil, 1200, 800), nil)
						if len(L.Nodes) == 0 {
							t.Fatalf("%s agents %s: no nodes", n, gb)
						}
						if bad := overlaps(L); len(bad) > 0 {
							t.Errorf("agents %q %s %s %s %s: %d overlaps, first %s", n, gb, dir, sp, base, len(bad), bad[0])
						}
						// Every edge joins two cards on the graph.
						for _, e := range L.Edges {
							if L.ByID[e.From] == nil || L.ByID[e.To] == nil {
								t.Errorf("edge %s joins missing cards", e.ID)
							}
						}
						// Regions don't overlap each other.
						var regions []*Group
						for _, g := range L.Groups {
							if g.Level == "region" && !g.Collapsed {
								regions = append(regions, g)
							}
						}
						for i, a := range regions {
							for _, b := range regions[i+1:] {
								if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
									t.Errorf("%s: regions %s and %s overlap", gb, a.Key, b.Key)
								}
							}
						}
					}
				}
			}
		}
	}
}

// The "+N sub-agents" chip hangs under its parent's last child, clear of
// the card above it.
// A tree's head has its room over the tree's topmost card, also when a
// card was put above its own place (a new draft goes where the person
// clicked, a card where it was dragged).
func TestTreeHeadClearOfMovedCards(t *testing.T) {
	w := mockWorkspace(t, "")
	for _, dir := range []Dir{"lr", "tb"} {
		for _, dy := range []float32{-30, -90, -400} {
			pr := defaultPrefs()
			pr.Dir, pr.Base = dir, "open"
			offsets := map[string]Offset{}
			for i := range w.Agents {
				if i%2 == 0 {
					offsets[w.Agents[i].ID] = Offset{X: 20, Y: dy}
				}
			}
			L := Compute(InputFrom(w, pr, nil, nil, offsets, 1200, 800), nil)
			trees := 0
			for _, gr := range L.Groups {
				if gr.Level != "tree" || gr.Collapsed || gr.Solo { // a one-agent tree has no head
					continue
				}
				trees++
				for _, a := range gr.Agents {
					if n := L.ByID[a.ID]; n != nil && n.Y < gr.Y+treeHead {
						t.Errorf("%s, moved by %v: the head of %q (top %v) is on the card %s (top %v)", dir, dy, gr.Title, gr.Y, n.ID, n.Y)
					}
				}
			}
			if trees == 0 {
				t.Fatal("no open tree")
			}
		}
	}
}

func TestChipClearOfCardAbove(t *testing.T) {
	w := mockWorkspace(t, "")
	L := Compute(InputFrom(w, defaultPrefs(), nil, nil, nil, 1200, 800), nil)
	chips := 0
	for _, n := range L.Nodes {
		if n.Kind != KindChip || n.Rounds != "" {
			continue
		}
		chips++
		if n.Hidden < 1 {
			t.Errorf("chip %s hides %d", n.ID, n.Hidden)
		}
		for _, o := range L.Nodes {
			if o == n || o.X >= n.X+n.W || n.X >= o.X+o.W || o.Y > n.Y {
				continue
			}
			if o.Y+o.H > n.Y {
				t.Errorf("chip %s at y %v overlaps %s ending at %v", n.ID, n.Y, o.ID, o.Y+o.H)
			}
		}
	}
	if chips == 0 {
		t.Fatal("the sample has no sub-agent chip")
	}
}

func positions(L *Layout) map[string][2]float32 {
	m := map[string][2]float32{}
	for _, n := range L.Nodes {
		m[n.ID] = [2]float32{n.X, n.Y}
	}
	return m
}

func TestLayoutDeterministic(t *testing.T) {
	w := mockWorkspace(t, "150")
	a := Compute(InputFrom(w, defaultPrefs(), nil, nil, nil, 1400, 900), nil)
	b := Compute(InputFrom(w, defaultPrefs(), nil, nil, nil, 1400, 900), nil)
	pa, pb := positions(a), positions(b)
	for id, p := range pa {
		if pb[id] != p {
			t.Fatalf("%s at %v then %v", id, p, pb[id])
		}
	}
}

// With an order snapshot applied, a change of status that the sort would
// reorder for keeps the regions, trees and siblings where they were;
// Desired says the order the sort wants, for the graph to apply later.
func TestLayoutOrderSnapshotHolds(t *testing.T) {
	w := mockWorkspace(t, "150")
	pr := defaultPrefs()
	pr.Base = "open"
	first := Compute(InputFrom(w, pr, nil, nil, nil, 1400, 900), nil)
	order := map[string]int{}
	for i, k := range first.Desired {
		order[k] = i
	}
	snap := Compute(InputFrom(w, pr, nil, order, nil, 1400, 900), nil)
	// Flip statuses: errors become done and done become errors.
	w2 := *w
	w2.Agents = append([]client.Agent(nil), w.Agents...)
	changed := 0
	for i := range w2.Agents {
		switch w2.Agents[i].Status {
		case client.StatusDone:
			w2.Agents[i].Status = client.StatusError
			changed++
		case client.StatusError:
			w2.Agents[i].Status = client.StatusDone
			changed++
		}
	}
	if changed == 0 {
		t.Fatal("nothing to change")
	}
	w2.Approvals = nil
	after := Compute(InputFrom(&w2, pr, nil, order, nil, 1400, 900), nil)
	ps, pa := positions(snap), positions(after)
	for id, p := range ps {
		if q, ok := pa[id]; ok && q != p {
			t.Errorf("%s moved from %v to %v under the snapshot", id, p, q)
		}
	}
	// Without the snapshot, the sort would order otherwise.
	free := Compute(InputFrom(&w2, pr, nil, nil, nil, 1400, 900), nil)
	same := len(free.Desired) == len(snap.Desired)
	for i := range free.Desired {
		if same && free.Desired[i] != snap.Desired[i] {
			same = false
		}
	}
	if same {
		t.Errorf("the change wants no other order; the test proves nothing")
	}
}

// New cards are marked as such against the previous layout; a filter keeps
// its agents' ancestors as ghosts.
func TestLayoutNewAndGhosts(t *testing.T) {
	w := mockWorkspace(t, "")
	pr := defaultPrefs()
	pr.Base = "open"
	L := Compute(InputFrom(w, pr, nil, nil, nil, 1200, 800), nil)
	prev := map[string]bool{}
	for _, n := range L.Nodes[1:] {
		prev[n.ID] = true
	}
	L2 := Compute(InputFrom(w, pr, nil, nil, nil, 1200, 800), prev)
	news := 0
	for _, n := range L2.Nodes {
		if n.IsNew {
			news++
		}
	}
	if news != 1 {
		t.Errorf("%d new cards, want 1", news)
	}
	// Keep one sub-agent: its parent and lead show as ghosts.
	var sub *client.Agent
	for i := range w.Agents {
		if w.Agents[i].Role == client.RoleSubagent && w.Agents[i].ParentID != "" {
			sub = &w.Agents[i]
			break
		}
	}
	if sub == nil {
		t.Skip("no sub-agent in the sample")
	}
	L3 := Compute(InputFrom(w, pr, map[string]bool{sub.ID: true}, nil, nil, 1200, 800), nil)
	if n := L3.ByID[sub.ID]; n == nil || n.Ghost {
		t.Fatalf("kept sub-agent missing or ghost: %+v", n)
	}
	if p := L3.ByID[sub.ParentID]; p == nil || !p.Ghost {
		t.Errorf("parent not a ghost: %+v", p)
	}
}

// By computer the sample's first team runs on two machines: it stays the
// first where the sort says so, and a refresh moves no card.
func TestGraphRefreshMovesNoCard(t *testing.T) {
	a := newApp(t, "")
	SetPrefs(a, func(p *Prefs) { p.GroupBy = ByDevice })
	tt, g := open(t, a, 1440, 900)
	first := g.s.lay.Peek()
	if first.Kept != "t:t-passkey@d:Studio Mac" {
		t.Errorf("kept open %q, not the most urgent team", first.Kept)
	}
	a.Refresh()
	frames(tt, 3, 16*time.Millisecond)
	again := g.s.lay.Peek()
	if again == first {
		t.Fatal("not laid out again")
	}
	for id, n := range first.ByID {
		if m := again.ByID[id]; m == nil || m.X != n.X || m.Y != n.Y {
			t.Errorf("%s moved from %v,%v: %+v", id, n.X, n.Y, m)
		}
	}
	if !g.s.reorderDue.IsZero() {
		t.Error("a reorder waits, though nothing changed")
	}
}

func BenchmarkLayout150(b *testing.B) {
	w := mockWorkspace(b, "150")
	pr := defaultPrefs()
	for i := 0; i < b.N; i++ {
		Compute(InputFrom(w, pr, nil, nil, nil, 1400, 900), nil)
	}
}

// A project bigger than the view folds its teams to summaries, but not
// all of them: while none is open, the first with something running or
// waiting stays open, and the first view frames it. The person's own
// fold wins; a view the work fits in keeps none.
func TestLayoutKeepsFirstTeamOpen(t *testing.T) {
	w := mockWorkspace(t, "")
	open := func(L *Layout) []string {
		var keys []string
		for _, g := range L.Groups {
			if g.Level == "tree" && !g.Collapsed && !g.Solo { // a one-agent tree is its card, never folded
				keys = append(keys, g.Key)
			}
		}
		return keys
	}
	pr := defaultPrefs()
	L := Compute(InputFrom(w, pr, nil, nil, nil, 730, 620), nil)
	big := false
	for _, g := range L.Groups {
		big = big || g.Big
	}
	if !big {
		t.Fatal("the sample fits 730 × 620: nothing to fold")
	}
	if keys := open(L); len(keys) != 1 || keys[0] != L.Kept {
		t.Fatalf("open trees %v, kept %q: want the kept one only", keys, L.Kept)
	}
	g := L.GroupByKey[L.Kept]
	if g == nil || !lively(g.Agents, ApprovalsOf(w)) {
		t.Errorf("kept %q: not a team with something going on", L.Kept)
	}
	if h := L.Home; g != nil && (h.X > g.X || h.Y > g.Y || h.X+h.W < g.X+g.W || h.Y+h.H < g.Y+g.H || h.H > g.H+80) {
		t.Errorf("home %v, want the kept tree %v", L.Home, g)
	}
	// the person folds it: folded
	pr.Fold = map[string]bool{"g:" + L.Kept: false}
	L2 := Compute(InputFrom(w, pr, nil, nil, nil, 730, 620), nil)
	if gr := L2.GroupByKey[L.Kept]; gr == nil || !gr.Collapsed {
		t.Errorf("folded by the person, still open")
	}
	// wide: as before, nothing kept
	L3 := Compute(InputFrom(w, defaultPrefs(), nil, nil, nil, 1200, 800), nil)
	if L3.Kept != "" || L3.Home != L3.Bounds {
		t.Errorf("wide: kept %q, home %v (bounds %v)", L3.Kept, L3.Home, L3.Bounds)
	}
}

// A tree of one agent is its card: open, with no head of its own.
func TestSoloTreeHasNoHead(t *testing.T) {
	w := mockWorkspace(t, "")
	pr := defaultPrefs()
	pr.Base = "closed"
	L := Compute(InputFrom(w, pr, nil, nil, nil, 1200, 800), nil)
	solo := 0
	for _, gr := range L.Groups {
		if gr.Level != "tree" || !gr.Solo {
			continue
		}
		solo++
		if gr.Collapsed || L.ByID["sum:"+gr.Key] != nil {
			t.Errorf("one-agent tree %q folded", gr.Title)
		}
	}
	if solo == 0 {
		t.Fatal("the sample has no one-agent tree")
	}
}
