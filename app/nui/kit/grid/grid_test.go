package grid

import (
	"fmt"
	"go/parser"
	"go/token"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// desk is SPEC §2's default computer layout.
func desk() []Placement {
	return []Placement{
		{"bot", "bot", 0, 0, 2, 4}, {"needs", "needs", 2, 0, 2, 3}, {"quota", "quota", 4, 0, 2, 3},
		{"running", "running", 2, 3, 2, 3}, {"routes", "routes", 4, 3, 2, 2}, {"org", "org", 0, 4, 2, 3},
		{"plan", "plan", 4, 5, 2, 2}, {"timeline", "timeline", 0, 7, 4, 2}, {"deliv", "deliv", 4, 7, 1, 1},
		{"devices", "devices", 5, 7, 1, 1},
	}
}

func find(l []Placement, id string) Placement {
	for _, p := range l {
		if p.ID == id {
			return p
		}
	}
	return Placement{}
}

// check fails when l has two widgets on one cell, a widget outside cols,
// or a widget that could move up (a hole above it).
func check(t *testing.T, l []Placement, cols int, what string) {
	t.Helper()
	for i, a := range l {
		if a.X < 0 || a.Y < 0 || a.W < 1 || a.H < 1 || a.X+a.W > cols || a.H > MaxH {
			t.Fatalf("%s: %v is outside the grid", what, a)
		}
		for j, b := range l {
			if i != j && Collide(a, b) {
				t.Fatalf("%s: %v and %v overlap", what, a, b)
			}
		}
		if a.Y > 0 {
			up := a
			up.Y--
			free := true
			for j, b := range l {
				if i != j && Collide(up, b) {
					free = false
				}
			}
			if free {
				t.Fatalf("%s: %v could move up: a hole", what, a)
			}
		}
	}
}

func TestDefaultIsCompact(t *testing.T) {
	l := desk()
	check(t, l, 6, "default")
	if got := Compact(Clone(l)); !reflect.DeepEqual(got, l) {
		t.Fatalf("compacting the default moved it:\n%v", got)
	}
}

func TestSwapSameSize(t *testing.T) {
	snap := desk()
	got := Arrange(snap, "needs", 4, 0, 2, 3, 6)
	if p := find(got, "needs"); p.X != 4 || p.Y != 0 {
		t.Fatalf("needs at %v", p)
	}
	if p := find(got, "quota"); p.X != 2 || p.Y != 0 {
		t.Fatalf("quota at %v, want swapped to 2,0", p)
	}
	check(t, got, 6, "swap")
	if !reflect.DeepEqual(snap, desk()) {
		t.Fatal("Arrange changed its snapshot")
	}
}

func TestCoveredMoveDown(t *testing.T) {
	snap := desk()
	// deliv (1×1) onto bot's corner: bot moves down below it.
	got := Arrange(snap, "deliv", 0, 0, 1, 1, 6)
	if p := find(got, "deliv"); p.X != 0 || p.Y != 0 {
		t.Fatalf("deliv at %v", p)
	}
	if p := find(got, "bot"); p.Y < 1 {
		t.Fatalf("bot not moved down: %v", p)
	}
	check(t, got, 6, "cover")
}

func TestDropBackRestores(t *testing.T) {
	snap := desk()
	for _, p := range snap {
		got := Arrange(snap, p.ID, p.X, p.Y, p.W, p.H, 6)
		if !reflect.DeepEqual(got, snap) {
			t.Fatalf("dropping %s back changed the layout:\n%v", p.ID, got)
		}
	}
	// A drag that went somewhere and came back: each step from the snapshot.
	_ = Arrange(snap, "bot", 4, 2, 2, 4, 6)
	if got := Arrange(snap, "bot", 0, 0, 2, 4, 6); !reflect.DeepEqual(got, snap) {
		t.Fatalf("back after a detour:\n%v", got)
	}
}

func TestResizeClamped(t *testing.T) {
	snap := desk()
	got := Arrange(snap, "deliv", 4, 7, 9, 20, 6)
	p := find(got, "deliv")
	if p.W != 6 || p.H != MaxH || p.X != 0 {
		t.Fatalf("deliv sized %v, want 6×%d at x 0", p, MaxH)
	}
	check(t, got, 6, "big")
	got = Arrange(snap, "bot", 0, 0, 0, -3, 6)
	if p := find(got, "bot"); p.W != 1 || p.H != 1 {
		t.Fatalf("bot sized %v, want 1×1", p)
	}
	check(t, got, 6, "small")
	x, y, w, h := Clamp(5, -2, 3, 0, 2)
	if x != 0 || y != 0 || w != 2 || h != 1 {
		t.Fatalf("Clamp = %d %d %d %d", x, y, w, h)
	}
}

func TestFirstFree(t *testing.T) {
	l := desk()
	if x, y := FirstFree(l, 1, 1, 6); x != 2 || y != 6 {
		// under running (2-3, rows 3-5), above timeline (row 7)
		t.Fatalf("1×1 at %d,%d", x, y)
	}
	if x, y := FirstFree(l, 2, 2, 6); x != 4 || y != 8 {
		// under deliv and devices (row 7), beside the timeline
		t.Fatalf("2×2 at %d,%d", x, y)
	}
	if x, y := FirstFree(nil, 2, 2, 6); x != 0 || y != 0 {
		t.Fatalf("empty: %d,%d", x, y)
	}
	if x, y := FirstFree(l, 9, 1, 6); x != 0 || y != 9 {
		t.Fatalf("too wide: %d,%d", x, y)
	}
}

func TestFit(t *testing.T) {
	// The computer's layout made to fit a phone's two columns.
	got := Fit(desk(), 2)
	check(t, got, 2, "fit")
	if len(got) != len(desk()) {
		t.Fatalf("Fit dropped widgets: %d", len(got))
	}
	dup := append(desk(), Placement{ID: "bot", Kind: "bot", W: 1, H: 1})
	if got := Fit(dup, 6); len(got) != len(desk()) {
		t.Fatalf("a repeated id kept: %d", len(got))
	}
}

// TestRandomDrags drags and resizes at random, hundreds of times, on both
// grids: every result has no overlap and no hole, and dropping back where
// the drag began gives the snapshot again.
func TestRandomDrags(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for _, cols := range []int{6, 2} {
		l := Fit(desk(), cols)
		for i := 0; i < 600; i++ {
			snap := Clone(l)
			m := snap[r.Intn(len(snap))]
			var x, y, w, h int
			if r.Intn(3) == 0 { // a resize at its place
				x, y, w, h = m.X, m.Y, r.Intn(cols+2)-1, r.Intn(MaxH+2)-1
			} else {
				x, y, w, h = r.Intn(cols+2)-1, r.Intn(Rows(snap)+3)-1, m.W, m.H
			}
			// A drag passes over cells before it rests: each from the snapshot.
			for s := 0; s < 3; s++ {
				check(t, Arrange(snap, m.ID, r.Intn(cols), r.Intn(Rows(snap)+2), m.W, m.H, cols), cols, "passing")
			}
			got := Arrange(snap, m.ID, x, y, w, h, cols)
			check(t, got, cols, fmt.Sprintf("cols %d step %d: %s to %d,%d %d×%d", cols, i, m.ID, x, y, w, h))
			if len(got) != len(snap) {
				t.Fatalf("step %d lost widgets", i)
			}
			if back := Arrange(snap, m.ID, m.X, m.Y, m.W, m.H, cols); !reflect.DeepEqual(back, snap) {
				t.Fatalf("cols %d step %d: dropping %s back did not restore\nsnap %v\ngot  %v", cols, i, m.ID, snap, back)
			}
			l = got
		}
	}
}

// TestStoredLayoutFitsThenArranges: a stored layout with overlaps, holes
// and sizes out of range goes through Fit, and drags on the result keep
// every rule (drop-back holds for the compact layout Fit gives).
func TestStoredLayoutFitsThenArranges(t *testing.T) {
	stored := []Placement{
		{"a", "a", 0, 3, 2, 2}, {"b", "b", 1, 3, 2, 2}, {"c", "c", 5, 9, 4, 12},
		{"d", "d", -1, 0, 0, 1}, {"e", "e", 2, 20, 1, 1},
	}
	for _, cols := range []int{6, 2} {
		l := Fit(Clone(stored), cols)
		check(t, l, cols, "fit")
		if len(l) != len(stored) {
			t.Fatalf("Fit lost widgets: %v", l)
		}
		for _, p := range l {
			if back := Arrange(l, p.ID, p.X, p.Y, p.W, p.H, cols); !reflect.DeepEqual(back, l) {
				t.Fatalf("cols %d: dropping %s back changed\n%v\n%v", cols, p.ID, l, back)
			}
			check(t, Arrange(l, p.ID, 0, 0, p.W, p.H, cols), cols, "to the top")
		}
	}
}

// TestImportsOnlyStd: grid is imported by nui's settings and kit imports
// nui, so grid must import nothing of the app's (or there is a cycle).
func TestImportsOnlyStd(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pkgs {
		for name, f := range p.Files {
			for _, im := range f.Imports {
				path := strings.Trim(im.Path.Value, `"`)
				if strings.Contains(path, ".") || strings.HasPrefix(path, "paddock/") {
					t.Errorf("%s imports %s: kit/grid uses the standard library only", name, path)
				}
			}
		}
	}
}
