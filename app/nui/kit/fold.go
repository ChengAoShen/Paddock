package kit

import (
	"github.com/egoist/mygo/ui"
)

// Fold lays a row out in the width there is, folded no further than it
// needs: a row wider than its box folds a step more, one that fit a step
// less unfolds, in the same frame. What each step takes away (words, then
// controls into a ⋯) is the row's, by Level. The box's width is its
// parent's to give; its height is height.
type Fold struct {
	// Level is how far the row folds now, 0 (none of it) to its most.
	Level *ui.Signal[int]
	box   ui.Element
	row   ui.Element
	high  func() float32
	most  int
	need  []float32 // the row's width at each level, as last laid out; 0: not known
}

// FoldRow makes box, an empty element, hold the row that row makes, height
// high (read again when Changed says so) and folding up to most steps.
func FoldRow(box ui.Element, most int, height func() float32, row func(f *Fold) ui.Element) *Fold {
	f := &Fold{Level: ui.NewSignal(0), box: box, high: height, most: most, need: make([]float32, most+1)}
	box.Children(func() { f.row = row(f) })
	box.Placer(f)
	ui.Watch(f.Level.Get, func(int, int) { box.Relayout() })
	return f
}

// At says, followed, whether the row is folded to level or further; Before
// that it is not.
func (f *Fold) At(level int) func() bool     { return func() bool { return f.Level.Get() >= level } }
func (f *Fold) Before(level int) func() bool { return func() bool { return f.Level.Get() < level } }

// Changed says that what the row says changed (a choice's name, a button
// more): how much room each step takes is not known now.
func (f *Fold) Changed() {
	clear(f.need)
	f.box.Relayout()
}

// ContentSize and Place are ui.Placer.
func (f *Fold) ContentSize() (w, h float32) { return 0, ui.Untrack(f.high) }

func (f *Fold) Place(w, h float32) {
	lv := f.Level.Peek()
	need, _ := f.row.MeasureWithin(1e5, h)
	f.need[lv] = need
	switch {
	case need > w && lv < f.most:
		f.Level.Set(lv + 1)
	case need <= w && lv > 0 && f.need[lv-1] <= w:
		f.Level.Set(lv - 1)
	}
	f.row.Place(0, 0, w, h)
}
