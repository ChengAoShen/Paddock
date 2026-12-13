// Package grid is the Overview's widget grid as plain computation
// (docs/SPEC-界面.md §2): where each widget sits, how a drag or a resize
// moves the others, and where a new one goes. It draws nothing.
//
// The rules follow the prototype's engine (design/prototype-v4/index.html:
// arrange, compact, firstFree):
//
//  1. every step is computed again from the layout as it was when the drag
//     began (the snapshot), never from the step before;
//  2. dropped on a widget of the same size, the two swap;
//  3. otherwise the dragged widget takes its cells and those it covers
//     move down;
//  4. then everything floats up, leaving no holes;
//  5. dropped back where it started, the layout is the snapshot again.
//
// The 120 ms rest before a new cell is taken is the page's (it is time,
// not placement).
package grid

import (
	"slices"
)

// MaxH is the tallest a widget may be, in rows.
const MaxH = 8

// Placement is one widget on the grid: its id (unique in a layout), its
// kind, and its cells (x, y the top left; w, h how many).
type Placement struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

// Collide reports whether a and b share a cell.
func Collide(a, b Placement) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// Clone is a copy of l.
func Clone(l []Placement) []Placement { return slices.Clone(l) }

func byYX(a, b Placement) int {
	if a.Y != b.Y {
		return a.Y - b.Y
	}
	return a.X - b.X
}

// Compact floats every widget up as far as it goes, top rows first, so the
// layout has no row a widget could move into. It changes l in place and
// returns it.
func Compact(l []Placement) []Placement {
	order := make([]int, len(l))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return byYX(l[a], l[b]) })
	done := make([]int, 0, len(l))
	hits := func(p Placement) bool {
		for _, j := range done {
			if Collide(l[j], p) {
				return true
			}
		}
		return false
	}
	for _, i := range order {
		for l[i].Y > 0 {
			l[i].Y--
			if hits(l[i]) {
				l[i].Y++
				break
			}
		}
		done = append(done, i)
	}
	return l
}

// Clamp keeps a size and place inside cols columns: w 1..cols, h 1..MaxH,
// x 0..cols-w, y ≥ 0.
func Clamp(x, y, w, h, cols int) (int, int, int, int) {
	cols = max(cols, 1)
	w = max(1, min(w, cols))
	h = max(1, min(h, MaxH))
	x = max(0, min(x, cols-w))
	y = max(0, y)
	return x, y, w, h
}

// Arrange is snap with the widget id moved to x, y and sized w×h, in a grid
// cols wide (the place and size clamped to it): the same-size widget there
// swaps with it, or else those it covers move down; then all float up.
// snap is not changed. An id not in snap gives snap back, compacted.
func Arrange(snap []Placement, id string, x, y, w, h, cols int) []Placement {
	l := Clone(snap)
	mi := slices.IndexFunc(l, func(p Placement) bool { return p.ID == id })
	if mi < 0 {
		return Compact(l)
	}
	m := l[mi]
	x, y, w, h = Clamp(x, y, w, h, cols)
	if w == m.W && h == m.H && (x != m.X || y != m.Y) {
		for i := range l {
			o := l[i]
			if i != mi && o.X == x && o.Y == y && o.W == m.W && o.H == m.H {
				l[i].X, l[i].Y = m.X, m.Y
				l[mi].X, l[mi].Y = x, y
				return Compact(l)
			}
		}
	}
	l[mi].X, l[mi].Y, l[mi].W, l[mi].H = x, y, w, h
	order := make([]int, 0, len(l)-1)
	for i := range l {
		if i != mi {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int { return byYX(l[a], l[b]) })
	placed := []int{mi}
	for _, i := range order {
		for slices.ContainsFunc(placed, func(j int) bool { return Collide(l[j], l[i]) }) {
			l[i].Y++
		}
		placed = append(placed, i)
	}
	return Compact(l)
}

// FirstFree is the first place, row by row and left to right, where a w×h
// widget fits among l in cols columns (w clamped to cols).
func FirstFree(l []Placement, w, h, cols int) (x, y int) {
	_, _, w, h = Clamp(0, 0, w, h, cols)
	for y := 0; ; y++ {
		for x := 0; x+w <= max(cols, 1); x++ {
			c := Placement{X: x, Y: y, W: w, H: h}
			if !slices.ContainsFunc(l, func(o Placement) bool { return Collide(o, c) }) {
				return x, y
			}
		}
	}
}

// Rows is how many rows l takes (0 for none).
func Rows(l []Placement) int {
	n := 0
	for _, p := range l {
		n = max(n, p.Y+p.H)
	}
	return n
}

// Fit is l made valid for cols columns: sizes and places clamped, ids made
// unique (a repeated one dropped), overlaps pushed down, then compacted.
// For a stored layout read back, or one made for a wider grid.
func Fit(l []Placement, cols int) []Placement {
	out := make([]Placement, 0, len(l))
	seen := map[string]bool{}
	for _, p := range l {
		if p.ID == "" || seen[p.ID] {
			continue
		}
		seen[p.ID] = true
		p.X, p.Y, p.W, p.H = Clamp(p.X, p.Y, p.W, p.H, cols)
		out = append(out, p)
	}
	slices.SortStableFunc(out, byYX)
	for i := range out {
		for slices.ContainsFunc(out[:i], func(o Placement) bool { return Collide(o, out[i]) }) {
			out[i].Y++
		}
	}
	return Compact(out)
}
