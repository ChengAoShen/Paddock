package graph

import (
	"maps"
	"math"
	"slices"
	"strings"
)

// Where the regions and the trees go. It is decided once (pack, breakRows)
// and remembered as a Place: the regions in columns, a region's trees in
// rows, whether a region bigger than the view shows its trees folded. What
// folds, opens, comes or grows changes only how high its row is, and so
// what is under it in its column: nothing goes to another column, or to
// another row. It is decided anew when the person asks for another order
// (relayout.go, packSig).
//
// A column is as wide as the widest region it had when it was made (Col.W)
// or, when one has grown wider since, as that one, which pushes the columns
// at its right; so are a tree's slot and its row. A layout is so made of
// the Place and of what is open alone: folding and opening again gives the
// same one back.

// Place is where the regions and the trees are. The layout gives back the
// one it was given with what it lacked (Layout.Place); it changes none.
type Place struct {
	Cols []Col
	Rows map[string][][]Slot // a region's trees ("t:<task>") and idle workflows ("wf:<id>")
	Big  map[string]bool     // whether a region shows its trees folded, by itself
	Keep string              // the tree that stays open all the same ("t:<task>")
}

// Col is a column of regions, from the top. W 0: as wide as they are now.
type Col struct {
	W    float32
	Keys []string
}

// Slot is a tree's place in its row.
type Slot struct {
	Key string
	W   float32
}

// Arranged is the order the person gave the regions and their trees, as it
// is kept: a Place's keys.
type Arranged struct {
	Cols [][]string            `json:"cols,omitempty"`
	Rows map[string][][]string `json:"rows,omitempty"`
}

func (p *Place) clone() *Place {
	out := &Place{Rows: map[string][][]Slot{}, Big: map[string]bool{}}
	if p == nil {
		return out
	}
	out.Keep = p.Keep
	maps.Copy(out.Big, p.Big)
	for _, c := range p.Cols {
		out.Cols = append(out.Cols, Col{c.W, slices.Clone(c.Keys)})
	}
	for k, rows := range p.Rows {
		out.Rows[k] = cloneRows(rows)
	}
	return out
}

func cloneRows[T any](rows [][]T) [][]T {
	out := make([][]T, len(rows))
	for i, r := range rows {
		out[i] = slices.Clone(r)
	}
	return out
}

// arranged is p's order; what it has no place for (the filters hide it) is
// kept where was had it.
func (p *Place) arranged(was *Arranged) *Arranged {
	out := &Arranged{Rows: map[string][][]string{}}
	for _, c := range p.Cols {
		out.Cols = append(out.Cols, slices.Clone(c.Keys))
	}
	for k, rows := range p.Rows {
		for _, r := range rows {
			var keys []string
			for _, s := range r {
				keys = append(keys, s.Key)
			}
			out.Rows[k] = append(out.Rows[k], keys)
		}
	}
	if was == nil {
		return out
	}
	out.Cols = keepMissing(out.Cols, was.Cols)
	for k, rows := range was.Rows {
		out.Rows[k] = keepMissing(out.Rows[k], rows)
	}
	return out
}

// keepMissing puts the keys of was that lines lack at the end of the line
// they were in, or of the last.
func keepMissing(lines, was [][]string) [][]string {
	has := map[string]bool{}
	for _, l := range lines {
		for _, k := range l {
			has[k] = true
		}
	}
	for i, l := range was {
		for _, k := range l {
			if has[k] {
				continue
			}
			if len(lines) == 0 {
				lines = append(lines, nil)
			}
			at := min(i, len(lines)-1)
			lines[at] = append(lines[at], k)
		}
	}
	return lines
}

// same: a and b order the same things alike.
func (a *Arranged) same(b *Arranged) bool {
	lines := func(x, y [][]string) bool { return slices.EqualFunc(x, y, slices.Equal[[]string]) }
	return lines(a.Cols, b.Cols) && maps.EqualFunc(a.Rows, b.Rows, lines)
}

// ranks are the places of the regions and of the trees in the order: down
// the first column, then the next; along the first row, then the next.
func (a *Arranged) ranks() map[string]int {
	out := map[string]int{}
	if a == nil {
		return out
	}
	add := func(lines [][]string) {
		for _, l := range lines {
			for _, k := range l {
				out[k] = len(out)
			}
		}
	}
	add(a.Cols)
	for _, k := range slices.Sorted(maps.Keys(a.Rows)) {
		add(a.Rows[k])
	}
	return out
}

func (b *block) w() float32 { return b.maxX - b.minX }
func (b *block) h() float32 { return b.maxY - b.minY }

// placeRows are the rows of a region's trees: those it had (rows), else the
// person's (own), else keys broken into rows no wider than most. What has
// no place yet goes last: in the last row while the region gets no wider
// for it.
func placeRows(rows [][]Slot, own [][]string, keys []string, blocks map[string]*block, gap, most float32) [][]Slot {
	var out [][]Slot
	seen := map[string]bool{}
	put := func(r []Slot, k string, w float32) []Slot {
		if blocks[k] == nil || seen[k] {
			return r
		}
		seen[k] = true
		if w == 0 {
			w = blocks[k].w()
		}
		return append(r, Slot{k, w})
	}
	line := func(r []Slot) {
		if len(r) > 0 {
			out = append(out, r)
		}
	}
	for _, r := range rows {
		var row []Slot
		for _, s := range r {
			row = put(row, s.Key, s.W)
		}
		line(row)
	}
	if len(rows) == 0 {
		for _, r := range own {
			var row []Slot
			for _, k := range r {
				row = put(row, k, 0)
			}
			line(row)
		}
	}
	width := func(r []Slot) (w float32) {
		for _, s := range r {
			w += s.W + gap
		}
		return w
	}
	if len(out) > 0 {
		most = 0
		for _, r := range out {
			most = max(most, width(r)-gap)
		}
	}
	for _, k := range keys {
		if seen[k] {
			continue
		}
		if n := len(out); n > 0 && width(out[n-1])+blocks[k].w() <= most {
			out[n-1] = put(out[n-1], k, 0)
		} else {
			line(put(nil, k, 0))
		}
	}
	return out
}

// layRows lays the trees out in their rows; at gets each one's rectangle.
func layRows(rows [][]Slot, blocks map[string]*block, gap float32, at func(key string, r Rect)) *block {
	out := &block{}
	var y float32
	for i, r := range rows {
		if i > 0 {
			y += gap
		}
		var x, high float32
		for _, s := range r {
			b := blocks[s.Key]
			at(s.Key, Rect{x, y, b.w(), b.h()})
			high = max(high, b.h())
			w := max(s.W, b.w())
			shift(b, x-b.minX, y-b.minY, out)
			out.maxX = max(out.maxX, x+w)
			x += w + gap
		}
		y += high
	}
	out.maxY = y
	return out
}

// narrowView is the width under which the view is a phone's: the regions
// are in one column.
const narrowView = 600

// placeCols are the columns of the regions: those they had (cols), else the
// person's (own), else keys packed so that the whole shows largest. A new
// region goes to the end of the shortest column.
func placeCols(cols []Col, own [][]string, keys []string, blocks map[string]*block, gap, viewW, viewH float32) []Col {
	var out []Col
	seen := map[string]bool{}
	keep := func(w float32, keys []string) {
		c := Col{W: w}
		for _, k := range keys {
			if blocks[k] != nil && !seen[k] {
				seen[k] = true
				c.Keys = append(c.Keys, k)
			}
		}
		if len(c.Keys) > 0 {
			out = append(out, c)
		}
	}
	for _, c := range cols {
		keep(c.W, c.Keys)
	}
	if len(out) == 0 {
		for _, l := range own {
			keep(0, l)
		}
	}
	if len(out) == 0 {
		out = pack(keys, blocks, gap, viewW, viewH)
		for _, k := range keys {
			seen[k] = true
		}
	}
	if viewW > 0 && viewW < narrowView && len(out) > 1 {
		one := Col{}
		for _, c := range out {
			one.W = max(one.W, c.W)
			one.Keys = append(one.Keys, c.Keys...)
		}
		out = []Col{one}
	}
	for i := range out {
		if out[i].W == 0 {
			for _, k := range out[i].Keys {
				out[i].W = max(out[i].W, blocks[k].w())
			}
		}
	}
	for _, k := range keys {
		if seen[k] {
			continue
		}
		i := shortest(out, blocks, gap)
		out[i].Keys = append(out[i].Keys, k)
		out[i].W = max(out[i].W, blocks[k].w())
	}
	return out
}

// shortest is the column that ends highest, the leftmost of them.
func shortest(cols []Col, blocks map[string]*block, gap float32) int {
	best, low := 0, float32(math.Inf(1))
	for i, c := range cols {
		var h float32
		for _, k := range c.Keys {
			h += blocks[k].h() + gap
		}
		if h < low-.5 {
			best, low = i, h
		}
	}
	return best
}

// pack puts keys, in order, each in the column that ends highest, in as
// many columns as show the whole largest in the view.
func pack(keys []string, blocks map[string]*block, gap, viewW, viewH float32) []Col {
	most := len(keys)
	if viewW <= 0 || viewH <= 0 {
		viewW, viewH = 1400, 900
	} else if viewW < narrowView {
		most = min(most, 1)
	}
	// The fit's margins (fitView: 40 around, 64 under, the toolbar).
	vw, vh := max(1, viewW-80), max(1, viewH-104)
	var best []Col
	var score float32
	for n := 1; n <= most; n++ {
		cols := make([]Col, n)
		for _, k := range keys {
			i := shortest(cols, blocks, gap)
			cols[i].Keys = append(cols[i].Keys, k)
			cols[i].W = max(cols[i].W, blocks[k].w())
		}
		var w, h float32
		for _, c := range cols {
			w += c.W + gap
			var high float32
			for _, k := range c.Keys {
				high += blocks[k].h() + gap
			}
			h = max(h, high)
		}
		if sc := min(vw/max(1, w-gap), vh/max(1, h-gap)); best == nil || sc > score*1.001 {
			best, score = cols, sc
		}
	}
	return best
}

// colKey names a column's rectangle in Layout.At.
func colKey(i int) string { return "col:" + itoa(i) }

// slotKey names a tree's rectangle in Layout.At: a team split across
// regions has one in each.
func slotKey(region, tree string) string { return region + slotSep + tree }

const slotSep = "\x00"

// layCols lays the regions out in their columns; at gets the rectangles of
// the regions and of the columns.
func layCols(cols []Col, blocks map[string]*block, gap float32, at func(key string, r Rect)) *block {
	out := &block{}
	var x float32
	for i, c := range cols {
		w := c.W
		for _, k := range c.Keys {
			w = max(w, blocks[k].w())
		}
		var y float32
		for _, k := range c.Keys {
			b := blocks[k]
			at(k, Rect{x, y, b.w(), b.h()})
			out.maxY = max(out.maxY, y+b.h())
			high := b.h()
			shift(b, x-b.minX, y-b.minY, out)
			y += high + gap
		}
		at(colKey(i), Rect{x, 0, w, max(0, y-gap)})
		out.maxX = x + w
		x += w + gap
	}
	return out
}

// ── Moving a region or a tree among the others ──

// dropT is where one being moved would land: in column (or row) line, before
// the at-th of the others there, or in a new one made before line. mark is
// where it shows, in world units.
type dropT struct {
	line, at int
	fresh    bool
	mark     Rect
}

// markW is how thick the mark of a landing place is.
const markW = 6

// dropRegion is where region key lands with the pointer at x, y.
func (L *Layout) dropRegion(key string, x, y, gap float32) dropT {
	cols := L.Place.Cols
	n := len(cols)
	last := L.At[colKey(n-1)]
	if x > last.X+last.W+gap/2 {
		return dropT{line: n, fresh: true, mark: Rect{last.X + last.W + gap, 0, Size[KindStrip][0], markW}}
	}
	i := 0
	for i < n-1 {
		if c := L.At[colKey(i)]; x < c.X+c.W+gap/2 {
			break
		}
		i++
	}
	c := L.At[colKey(i)]
	d := dropT{line: i, mark: Rect{c.X, -gap/2 - markW/2, c.W, markW}}
	for _, k := range cols[i].Keys {
		if k == key {
			continue
		}
		if r := L.At[k]; y > r.Y+r.H/2 {
			d.at++
			d.mark.Y = r.Y + r.H + gap/2 - markW/2
		}
	}
	return d
}

// dropTree is where tree key of region lands with the pointer at x, y: it
// stays in its region.
func (L *Layout) dropTree(region, key string, x, y, gap float32) (dropT, bool) {
	rows := L.Place.Rows[region]
	reg := L.At[region]
	at := func(s Slot) Rect { return L.At[slotKey(region, s.Key)] }
	across := func(line int, y float32) dropT {
		return dropT{line: line, fresh: true, mark: Rect{reg.X + pad, y - markW/2, max(0, reg.W-2*pad), markW}}
	}
	for i, r := range rows {
		top, end := at(r[0]).Y, float32(0)
		own := false
		var others []Slot
		for _, s := range r {
			end = max(end, at(s).Y+at(s).H)
			if s.Key == key {
				own = true
			} else {
				others = append(others, s)
			}
		}
		if y < top-gap/4 {
			return across(i, top-gap/2), true
		}
		if y > end+gap/4 {
			continue
		}
		if len(others) == 0 {
			return dropT{}, false // its own place
		}
		if one := at(others[0]); !own && len(others) == 1 && x < one.X+one.W {
			if y < one.Y+one.H/2 {
				return across(i, top-gap/2), true
			}
			return across(i+1, end+gap/2), true
		}
		d := dropT{line: i, mark: Rect{at(others[0]).X - gap/2 - markW/2, top, markW, end - top}}
		for _, s := range others {
			if o := at(s); x > o.X+o.W/2 {
				d.at++
				d.mark.X = o.X + o.W + gap/2 - markW/2
			}
		}
		return d, true
	}
	if len(rows) == 0 {
		return dropT{}, false
	}
	var end float32
	for _, s := range rows[len(rows)-1] {
		end = max(end, at(s).Y+at(s).H)
	}
	return across(len(rows), end+gap/2), true
}

// moved is lines with x, which is keyed key, at d.
func moved[T any](lines [][]T, d dropT, is func(T) bool) [][]T {
	var it []T
	out := make([][]T, 0, len(lines)+1)
	for _, l := range lines {
		var rest []T
		for _, v := range l {
			if is(v) {
				it = append(it, v)
			} else {
				rest = append(rest, v)
			}
		}
		out = append(out, rest)
	}
	if len(it) == 0 {
		return lines
	}
	if d.fresh {
		out = slices.Insert(out, min(d.line, len(out)), it[:1])
	} else if d.line < len(out) {
		out[d.line] = slices.Insert(out[d.line], min(d.at, len(out[d.line])), it[0])
	}
	return slices.DeleteFunc(out, func(l []T) bool { return len(l) == 0 })
}

func (p *Place) colKeys() [][]string {
	out := make([][]string, len(p.Cols))
	for i, c := range p.Cols {
		out[i] = c.Keys
	}
	return out
}

// setCols gives the regions other columns: one with the regions it had
// keeps its width.
func (p *Place) setCols(lines [][]string) {
	was := p.Cols
	p.Cols = nil
	for _, l := range lines {
		c := Col{Keys: l}
		for _, o := range was {
			if slices.Equal(o.Keys, l) {
				c.W = o.W
			}
		}
		p.Cols = append(p.Cols, c)
	}
}

// move puts tree key of region (or the region, for key "") at d.
func (p *Place) move(region, key string, d dropT) {
	if key == "" {
		p.setCols(moved(p.colKeys(), d, func(k string) bool { return k == region }))
		return
	}
	p.Rows[region] = moved(p.Rows[region], d, func(s Slot) bool { return s.Key == key })
}

// front puts tree key of region (or the region) before all the others.
func (p *Place) front(region, key string) {
	p.move(region, key, dropT{fresh: key != "" && len(p.Rows[region]) > 0 && len(p.Rows[region][0]) == 1})
}

// step changes places with the one before (by -1) or after (1) it in the
// order (Arranged.ranks); false where there is none, and nothing changes.
func (p *Place) step(region, key string, by int, do bool) bool {
	if key == "" {
		lines := cloneRows(p.colKeys())
		if !swap(lines, by, func(k string) bool { return k == region }) {
			return false
		}
		if do {
			p.setCols(lines)
		}
		return true
	}
	lines := cloneRows(p.Rows[region])
	if !swap(lines, by, func(s Slot) bool { return s.Key == key }) {
		return false
	}
	if do {
		p.Rows[region] = lines
	}
	return true
}

func swap[T any](lines [][]T, by int, is func(T) bool) bool {
	var all []*T
	at := -1
	for _, l := range lines {
		for i := range l {
			if is(l[i]) {
				at = len(all)
			}
			all = append(all, &l[i])
		}
	}
	to := at + by
	if at < 0 || to < 0 || to >= len(all) {
		return false
	}
	*all[at], *all[to] = *all[to], *all[at]
	return true
}

// regionOfTree is the region a tree's group (Group.Key) is in.
func (p *Place) regionOfTree(tk string) (region, tree string) {
	tree, region, ok := strings.Cut(tk, "@")
	if ok {
		return region, tree
	}
	for r, rows := range p.Rows {
		for _, row := range rows {
			if slices.ContainsFunc(row, func(s Slot) bool { return s.Key == tree }) {
				return r, tree
			}
		}
	}
	return "", tree
}
