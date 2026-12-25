package graph

import (
	"maps"
	"math/rand"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

// foldKeys are the regions and trees of L that fold.
func foldKeys(L *Layout) []string {
	var out []string
	for _, gr := range L.Groups {
		if !gr.Solo {
			out = append(out, gr.Key)
		}
	}
	return out
}

func regionColumn(p *Place, key string) int {
	return slices.IndexFunc(p.Cols, func(c Col) bool { return slices.Contains(c.Keys, key) })
}

// checkFold says what moved between was and now, laid out from the same
// places with region folded or opened, that should not have.
func checkFold(t *testing.T, what string, was, now *Layout, region string) {
	t.Helper()
	if !was.Place.arranged(nil).same(now.Place.arranged(nil)) {
		t.Errorf("%s: the places changed", what)
	}
	col := regionColumn(was.Place, region)
	above := true
	for i, c := range was.Place.Cols {
		for _, k := range c.Keys {
			a, b := was.At[k], now.At[k]
			if i <= col && a.X != b.X {
				t.Errorf("%s: %s went from x %v to %v", what, k, a.X, b.X)
			}
			if (i != col || above) && a.Y != b.Y {
				t.Errorf("%s: %s went from y %v to %v", what, k, a.Y, b.Y)
			}
			if k == region {
				above = false
			}
		}
	}
	// The columns at the right move together, and only for a wider one.
	grew := now.At[colKey(col)].W - was.At[colKey(col)].W
	for i := col + 1; i < len(was.Place.Cols); i++ {
		if d := now.At[colKey(i)].X - was.At[colKey(i)].X; abs32(d-grew) > .5 {
			t.Errorf("%s: column %d moved by %v, its left neighbour grew by %v", what, i, d, grew)
		}
	}
	if bad := overlaps(now); len(bad) > 0 {
		t.Errorf("%s: %s", what, bad[0])
	}
}

// Folding or opening each region and tree moves only what is under it, and
// back again gives the same layout.
func TestFoldMovesOnlyWhatIsUnder(t *testing.T) {
	w := mockWorkspace(t, "150")
	for _, base := range []FoldBase{"auto", "open", "closed"} {
		for _, dir := range []Dir{"lr", "tb"} {
			pr := defaultPrefs()
			pr.Base, pr.Dir = base, dir
			lay := func(place *Place, order map[string]int) *Layout {
				inp := InputFrom(w, pr, nil, order, nil, 1400, 900)
				inp.Place = place
				return Compute(inp, nil)
			}
			first := lay(nil, nil)
			was := lay(first.Place, orderOf(first))
			order := orderOf(first)
			if len(was.Place.Cols) < 2 {
				t.Fatalf("%s: %d columns", base, len(was.Place.Cols))
			}
			for _, key := range foldKeys(was) {
				gr := was.GroupByKey[key]
				region := key
				if gr.Level == "tree" {
					region, _ = was.Place.regionOfTree(key)
				}
				what := string(base) + " " + string(dir) + " " + key
				pr.Fold = map[string]bool{"g:" + key: gr.Collapsed}
				now := lay(was.Place, order)
				if now.GroupByKey[key].Collapsed == gr.Collapsed {
					t.Fatalf("%s did not fold or open", what)
				}
				for _, o := range was.Groups { // no other folds or opens
					if n := now.GroupByKey[o.Key]; n != nil && o.Key != key && n.Collapsed != o.Collapsed {
						t.Errorf("%s: %s folded or opened too", what, o.Key)
					}
				}
				checkFold(t, what, was, now, region)
				pr.Fold = map[string]bool{"g:" + key: !gr.Collapsed}
				if back := lay(now.Place, order); !maps.Equal(positions(back), positions(was)) {
					t.Errorf("%s and back is another layout", what)
				}
			}
		}
	}
}

// However regions and trees are folded, nothing overlaps nor changes column.
func TestFoldsNeverOverlap(t *testing.T) {
	w := mockWorkspace(t, "150")
	r := rand.New(rand.NewSource(1))
	for _, by := range GroupBys {
		pr := defaultPrefs()
		pr.GroupBy = by
		inp := InputFrom(w, pr, nil, nil, nil, 1400, 900)
		L := Compute(inp, nil)
		start := L.Place.arranged(nil)
		all := foldKeys(L)
		for range 80 {
			key := all[r.Intn(len(all))]
			pr.Fold["g:"+baseKey(key)] = r.Intn(2) == 0
			inp = InputFrom(w, pr, nil, orderOf(L), nil, 1400, 900)
			inp.Place = L.Place
			L = Compute(inp, nil)
			if bad := overlaps(L); len(bad) > 0 {
				t.Fatalf("%s after %s: %s", by, key, bad[0])
			}
			if !L.Place.arranged(nil).same(start) {
				t.Fatalf("%s after %s: the places changed", by, key)
			}
		}
	}
}

// A new region goes last in a column, the others stay in theirs.
func TestNewRegionGoesLast(t *testing.T) {
	w := mockWorkspace(t, "150")
	inp := InputFrom(w, defaultPrefs(), nil, nil, nil, 1400, 900)
	full := Compute(inp, nil)
	gone := full.Place.Cols[0].Keys[0]
	pl := full.Place.clone()
	pl.Cols[0].Keys = pl.Cols[0].Keys[1:]
	delete(pl.Rows, gone)
	inp.Place = pl
	L := Compute(inp, nil)
	c := L.Place.Cols[regionColumn(L.Place, gone)]
	if c.Keys[len(c.Keys)-1] != gone {
		t.Errorf("%s is not last in %v", gone, c.Keys)
	}
	for i, was := range pl.Cols {
		if now := L.Place.Cols[i].Keys; !slices.Equal(now[:len(was.Keys)], was.Keys) {
			t.Errorf("column %d was %v, is %v", i, was.Keys, now)
		}
	}
}

// headAt is where the head or folded card of group key shows its title.
func headAt(t *testing.T, g *gview, key string) ui.Point {
	t.Helper()
	L := g.s.lay.Peek()
	gr := L.GroupByKey[key]
	if gr == nil {
		t.Fatalf("no group %s", key)
	}
	if n := L.ByID["sum:"+key]; n != nil {
		return screen(g, n.X+n.W/2, n.Y+n.H/2)
	}
	if gr.Level == "region" {
		b := g.s.heads[key].Bounds()
		return ui.Point{X: b.X + b.W*.4, Y: b.Y + b.H/2}
	}
	return screen(g, gr.X+50, gr.Y+16)
}

// showGroup brings the head of group key to the middle, at zoom k.
func showGroup(tt *ui.Tester, g *gview, key string, k float32) {
	gr := g.s.lay.Peek().GroupByKey[key]
	g.look(tt, viewT{k: k, tx: g.s.W/3 - gr.X*k, ty: g.s.H/3 - gr.Y*k})
}

// Folding from a head and opening again leaves the zoom and the view alone,
// and what was pressed under the pointer.
func TestFoldKeepsTheView(t *testing.T) {
	tt, g := open(t, newApp(t, "150"), 1440, 900)
	dir := os.Getenv("NUI_SHOTS")
	nuitest.Shot(t, tt, dir, "fold-before")
	view, was := g.s.view.Peek(), positions(g.s.lay.Peek())
	region := ""
	for _, gr := range g.s.lay.Peek().Groups {
		if gr.Level == "region" && !gr.Collapsed && region == "" {
			region = gr.Key
		}
	}
	at := g.s.lay.Peek().At[region]
	g.fold("g:"+region, false)
	frames(tt, 40, 16*time.Millisecond)
	nuitest.Shot(t, tt, dir, "fold-after")
	if v := g.s.view.Peek(); v != view {
		t.Errorf("folding moved the view from %+v to %+v", view, v)
	}
	if now := g.s.lay.Peek().At[region]; now.X != at.X || now.Y != at.Y {
		t.Errorf("the folded region went from %v to %v", at, now)
	}
	// The strip is under the pointer that folded it: a click there opens it.
	tt.ClickAt(headAt(t, g, region))
	frames(tt, 40, 16*time.Millisecond)
	if v := g.s.view.Peek(); v != view {
		t.Errorf("opening moved the view from %+v to %+v", view, v)
	}
	if !maps.Equal(positions(g.s.lay.Peek()), was) {
		t.Error("folded and opened, the layout is another")
	}

	// A head stuck under the toolbar: its strip comes where it was.
	r := g.s.lay.Peek().At[region]
	g.look(tt, viewT{k: 1, tx: 100 - r.X, ty: -r.Y - r.H/2})
	head := g.s.heads[region]
	if !head.Valid() {
		t.Fatal("no head stuck")
	}
	p := ui.Point{X: head.Bounds().X + 14, Y: head.Bounds().Y + head.Bounds().H/2}
	tt.ClickAt(p)
	frames(tt, 40, 16*time.Millisecond)
	n := g.s.lay.Peek().ByID["sum:"+region]
	if n == nil {
		t.Fatal("the stuck head's button did not fold the region")
	}
	a, b := screen(g, n.X, n.Y), screen(g, n.X+n.W, n.Y+n.H)
	if p.X < a.X || p.X > b.X || p.Y < a.Y || p.Y > b.Y {
		t.Errorf("pressed at %v, the folded region is at %v to %v", p, a, b)
	}
	if k := g.s.view.Peek().k; k != 1 {
		t.Errorf("the zoom went to %v", k)
	}
}

// A project dragged by its head makes the order the person's, and it stays
// after a refresh, in another run, and while another sort was chosen.
func TestDragARegion(t *testing.T) {
	a := newApp(t, "150")
	tt, g := open(t, a, 1440, 900)
	cols := g.s.place.Cols
	key, to := cols[0].Keys[0], cols[1].Keys[0]
	k := float32(.4)
	showGroup(tt, g, key, k)
	r := g.s.lay.Peek().At[to]
	from, target := headAt(t, g, key), screen(g, r.X+r.W/2, r.Y+4)
	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + 3, Y: from.Y})
	if g.s.move.Peek().on {
		t.Error("a press that hardly moved drags")
	}
	tt.MoveTo(ui.Point{X: from.X + 30, Y: from.Y})
	tt.MoveTo(target)
	if m := g.s.move.Peek(); !m.on || !m.ok || m.region != key || m.tree != "" {
		t.Fatalf("dragging the head: %+v", m)
	}
	if _, ok := tt.Find("It goes here"); !ok {
		t.Error("no mark where it lands")
	}
	nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "drag-region")
	view := g.s.view.Peek()
	tt.ReleaseButton(target, 0)
	frames(tt, 40, 16*time.Millisecond)
	if g.s.view.Peek() != view {
		t.Error("letting go moved the view")
	}
	if pr := CurrentPrefs(a); pr.Sort != SortManual {
		t.Fatalf("the sort is %s after a drag", pr.Sort)
	}
	want := g.s.place.arranged(nil)
	if want.Cols[regionColumn(g.s.place, key)][0] != key || !slices.Contains(want.Cols[regionColumn(g.s.place, key)], to) {
		t.Fatalf("%s is not before %s: %v", key, to, want.Cols)
	}
	if len(CurrentPrefs(a).Pos[ByProject]) != 0 {
		t.Error("the drag moved a card too")
	}
	stays := func(when string, g *gview) {
		t.Helper()
		if got := g.s.place.arranged(nil); !got.same(want) {
			t.Errorf("%s the order is %v, not %v", when, got.Cols, want.Cols)
		}
	}
	a.Refresh()
	frames(tt, 5, 16*time.Millisecond)
	stays("after a refresh", g)
	SetSort(a, SortName)
	frames(tt, 5, 16*time.Millisecond)
	if g.s.place.arranged(nil).same(want) {
		t.Error("by name, the order is still the person's")
	}
	SetSort(a, SortManual)
	frames(tt, 5, 16*time.Millisecond)
	stays("chosen again,", g)

	// Another run: what is kept is read again.
	b, _ := nuitest.App(t, sample.New(false), "en", "/board")
	b.SavePref("graph", CurrentPrefs(a))
	_, again := open(t, b, 1440, 900)
	stays("in another run", again)
}

// A task dragged by its title moves in its project; ⌘Z takes it back. Its
// lead's card dragged moves the card alone.
func TestDragATree(t *testing.T) {
	a := newApp(t, "150")
	QuickFold(a, "open")
	tt, g := open(t, a, 1440, 900)
	region, tree := "", ""
	for _, r := range slices.Sorted(maps.Keys(g.s.place.Rows)) {
		rows := g.s.place.Rows[r]
		if len(rows) > 1 && region == "" {
			if gr := g.s.lay.Peek().GroupByKey[rows[0][0].Key]; gr != nil && !gr.Solo {
				region, tree = r, rows[0][0].Key
			}
		}
	}
	if region == "" {
		t.Fatal("no region with two rows of trees")
	}
	was := g.s.place.arranged(nil)
	r := g.s.lay.Peek().At[region]
	g.look(tt, viewT{k: .3, tx: 60 - r.X*.3, ty: 120 - r.Y*.3})
	from, target := headAt(t, g, tree), screen(g, r.X+60, r.Y+r.H+100)
	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X, Y: from.Y + 20})
	tt.MoveTo(target)
	if m := g.s.move.Peek(); m.tree != tree || m.region != region || !m.ok {
		t.Fatalf("dragging the title: %+v", m)
	}
	nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "drag-tree")
	tt.ReleaseButton(target, 0)
	frames(tt, 40, 16*time.Millisecond)
	rows := g.s.place.Rows[region]
	if last := rows[len(rows)-1]; len(last) != 1 || last[0].Key != tree {
		t.Errorf("%s is not alone in the last row: %v", tree, rows)
	}
	if bad := overlaps(g.s.lay.Peek()); len(bad) > 0 {
		t.Error(bad[0])
	}
	g.undoLast()
	frames(tt, 40, 16*time.Millisecond)
	if !g.s.place.arranged(nil).same(was) || CurrentPrefs(a).Sort != SortAttention {
		t.Error("undone, the order is not the one before")
	}

	card := g.s.lay.Peek().ByID[g.s.lay.Peek().GroupByKey[tree].Agents[0].ID]
	if card == nil {
		t.Fatalf("no card in %s (%+v)", tree, g.s.lay.Peek().GroupByKey[tree])
	}
	centre(t, tt, g, card.ID, 1)
	from = screen(g, card.X+card.W/3, card.Y+card.H/2)
	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + 60, Y: from.Y + 30})
	if g.s.move.Peek().on {
		t.Error("a card dragged moves its tree among the others")
	}
	tt.ReleaseButton(ui.Point{X: from.X + 60, Y: from.Y + 30}, 0)
	frames(tt, 5, 16*time.Millisecond)
	if pr := CurrentPrefs(a); pr.Sort != SortAttention || pr.Pos[ByProject][card.ID] == (Offset{}) {
		t.Errorf("a card dragged: sort %s, place %v", pr.Sort, pr.Pos[ByProject])
	}
}

// Escape leaves a region being dragged where it was.
func TestDragEscape(t *testing.T) {
	a := newApp(t, "150")
	tt, g := open(t, a, 1440, 900)
	key := g.s.place.Cols[0].Keys[0]
	showGroup(tt, g, key, .4)
	from := headAt(t, g, key)
	to := ui.Point{X: from.X + 300, Y: from.Y + 200}
	tt.PressButton(from, 0, 1)
	tt.MoveTo(to)
	tt.Key(0, ui.KeyEscape)
	tt.MoveTo(ui.Point{X: to.X + 40, Y: to.Y})
	tt.ReleaseButton(to, 0)
	frames(tt, 5, 16*time.Millisecond)
	if g.s.move.Peek().on || CurrentPrefs(a).Sort != SortAttention {
		t.Error("Escape did not end the drag")
	}
}

// The head's menu moves its project one place, for the keyboard, and pins
// it first without moving the others.
func TestHeadMenuMoves(t *testing.T) {
	a := newApp(t, "150")
	tt, g := open(t, a, 1440, 900)
	flat := func() (out []string) {
		for _, c := range g.s.place.Cols {
			out = append(out, c.Keys...)
		}
		return out
	}
	was := flat()
	key := was[0]
	at := func(key string) {
		showGroup(tt, g, key, .5)
		tt.RightClickAt(headAt(t, g, key))
		tt.Frame()
	}
	at(key)
	if it := menu(tt); len(it) < 4 || it[0] != "Move earlier" || it[1] != "Move later" {
		t.Fatalf("the head's menu is %q", it)
	}
	choose(t, tt, "Move later")
	if now := flat(); now[0] != was[1] || now[1] != key || !slices.Equal(now[2:], was[2:]) {
		t.Errorf("moved later: %v, was %v", now, was)
	}
	if CurrentPrefs(a).Sort != SortManual {
		t.Error("the menu left the sort automatic")
	}
	last := flat()[len(was)-1]
	at(last)
	choose(t, tt, "Pin to top")
	if now := flat(); now[0] != last {
		t.Errorf("pinned: %v", now)
	}
	if !slices.Contains(CurrentPrefs(a).PinTop, last) {
		t.Error("not pinned")
	}
}

// A task of one agent has no title: its card's menu moves it.
func TestSoloCardMenuMoves(t *testing.T) {
	tt, g := open(t, newApp(t, ""), 1440, 900)
	for _, gr := range g.s.lay.Peek().Groups {
		if gr.Solo {
			id := gr.Agents[0].ID
			rightClickCard(t, tt, g, id)
			if !slices.Contains(menu(tt), "Move later") {
				t.Errorf("%s: %q", id, menu(tt))
			}
			return
		}
	}
	t.Fatal("no task of one agent in the sample")
}

// The order the sort wants waits a minute after a fold, and for the pointer
// to leave the graph.
func TestReorderWaits(t *testing.T) {
	tt, g := open(t, newApp(t, "150"), 1440, 900)
	due := func() bool { return !g.s.reorderDue.IsZero() }
	tt.MoveTo(ui.Point{X: 5, Y: -5})
	g.fold("g:"+g.s.place.Cols[0].Keys[0], false)
	frames(tt, 3, 16*time.Millisecond)
	g.reorderIn(time.Millisecond)
	for range 5 {
		tt.Advance(10 * time.Second)
	}
	if !due() {
		t.Fatal("reordered within a minute of a fold")
	}
	tt.MoveTo(mid(g.root.Bounds()))
	for range 5 {
		tt.Advance(10 * time.Second)
	}
	if !due() {
		t.Fatal("reordered under the pointer")
	}
	g.pointer(false)
	for range 6 {
		tt.Advance(reorderAfter)
	}
	if due() {
		t.Fatal("never reordered once the pointer left")
	}
}

// The timeline's and the columns' list follows the person's order.
func TestSortBoardManual(t *testing.T) {
	a := newApp(t, "150")
	tt, g := open(t, a, 1440, 900)
	first := g.s.place.Cols[0].Keys[0]
	g.rearrange(func(pl *Place) { pl.move(first, "", dropT{line: len(pl.Cols), fresh: true}) }, nil)
	frames(tt, 3, 16*time.Millisecond)
	w := g.w()
	tasks, _ := boardTasks(w)
	project := map[string]string{}
	for _, x := range tasks {
		project[x.ID] = "p:" + x.ProjectID
	}
	var got []string
	for _, ag := range SortBoard(a, w, w.Agents) {
		if p := project[ag.TaskID]; p != "" && (len(got) == 0 || got[len(got)-1] != p) {
			got = append(got, p)
		}
	}
	var want []string
	for _, c := range g.s.place.Cols {
		for _, k := range c.Keys {
			if slices.Contains(got, k) {
				want = append(want, k)
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the list has the projects as %v, the graph %v", got, want)
	}
}
