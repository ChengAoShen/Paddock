package home

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"

	// The widget kinds the default layout places.
	_ "paddock/app/nui/pages/board"
	_ "paddock/app/nui/pages/deliverables"
	_ "paddock/app/nui/pages/devices"
	_ "paddock/app/nui/pages/plan"
	_ "paddock/app/nui/pages/quotas"
	_ "paddock/app/nui/pages/routing"
)

// placed is l's placement of id.
func placed(t *testing.T, l []grid.Placement, id string) grid.Placement {
	t.Helper()
	i := slices.IndexFunc(l, func(p grid.Placement) bool { return p.ID == id })
	if i < 0 {
		t.Fatalf("no %q in %+v", id, l)
	}
	return l[i]
}

func noOverlap(t *testing.T, l []grid.Placement, cols int) {
	t.Helper()
	for i, a := range l {
		if a.X < 0 || a.X+a.W > cols || a.Y < 0 {
			t.Errorf("%+v is outside %d columns", a, cols)
		}
		for _, b := range l[i+1:] {
			if grid.Collide(a, b) {
				t.Errorf("%+v overlaps %+v", a, b)
			}
		}
	}
}

// A drag's move waits for the pointer to rest restFor on a cell; a
// cell left before then changes nothing; going back to where it began
// gives the layout it began with.
func TestStepDragRestsBeforeMoving(t *testing.T) {
	const cw = 178
	l := defaultDesk()
	start := placed(t, l, "quota") // 4,0,2,3
	d := &dragState{id: "quota", snap: grid.Clone(l), cur: grid.Clone(l), start: start, moved: true}
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	// Two cells left: the needs widget's place (same size: they swap).
	d.dx = -2 * (cw + gap)
	stepDrag(d, cw, deskCols, t0)
	if !slices.Equal(d.cur, l) {
		t.Fatalf("moved before resting: %+v", d.cur)
	}
	stepDrag(d, cw, deskCols, t0.Add(restFor-time.Millisecond))
	if !slices.Equal(d.cur, l) {
		t.Fatalf("moved at %v: %+v", restFor-time.Millisecond, d.cur)
	}
	stepDrag(d, cw, deskCols, t0.Add(restFor))
	if q, n := placed(t, d.cur, "quota"), placed(t, d.cur, "needs"); q.X != 2 || q.Y != 0 || n.X != 4 || n.Y != 0 {
		t.Fatalf("after resting: quota %+v needs %+v", q, n)
	}
	noOverlap(t, d.cur, deskCols)

	// Passing over another cell without resting keeps the last layout.
	swapped := grid.Clone(d.cur)
	t1 := t0.Add(time.Second)
	d.dx, d.dy = -4*(cw+gap), 3*(rowH+gap)
	stepDrag(d, cw, deskCols, t1)
	stepDrag(d, cw, deskCols, t1.Add(50*time.Millisecond))
	if !slices.Equal(d.cur, swapped) {
		t.Fatalf("a cell passed over moved the others: %+v", d.cur)
	}

	// Back where it began: after the rest, the layout it began with.
	t2 := t1.Add(time.Second)
	d.dx, d.dy = 0, 0
	stepDrag(d, cw, deskCols, t2)
	stepDrag(d, cw, deskCols, t2.Add(restFor))
	got, want := grid.Clone(d.cur), grid.Clone(l)
	slices.SortFunc(got, func(a, b grid.Placement) int { return cmpID(a, b) })
	slices.SortFunc(want, func(a, b grid.Placement) int { return cmpID(a, b) })
	if !slices.Equal(got, want) {
		t.Fatalf("drop back:\n got %+v\nwant %+v", got, want)
	}
}

func cmpID(a, b grid.Placement) int {
	switch {
	case a.ID < b.ID:
		return -1
	case a.ID > b.ID:
		return 1
	}
	return 0
}

// A resize takes its size at once, clamped to the columns left.
func TestStepDragResizeAtOnce(t *testing.T) {
	const cw = 178
	l := defaultDesk()
	start := placed(t, l, "deliv") // 4,7,1,1
	d := &dragState{id: "deliv", resize: true, snap: grid.Clone(l), cur: grid.Clone(l), start: start, moved: true}
	d.dx, d.dy = 5*(cw+gap), rowH+gap
	stepDrag(d, cw, deskCols, time.Now())
	if got := placed(t, d.cur, "deliv"); got.W != 2 || got.H != 2 || got.X != 4 || got.Y != 7 {
		t.Fatalf("resized to %+v, want 4,7 2×2 (clamped to the columns left)", got)
	}
	noOverlap(t, d.cur, deskCols)
}

// overview is the Overview of the sample workspace at 1440×1400, the
// jiggle frozen and the drag's clock the test's.
func overview(t *testing.T, phone bool) (*nui.App, *nui.SourceBackend, *ui.Tester, *time.Time) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(a.Close)
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.Local)
	clock = func() time.Time { return now }
	t.Cleanup(func() { clock = time.Now })
	gridStateOf(a).noJiggle = true
	view, w, h := a.View, 1440, 1400 // tall enough for every row
	if phone {
		view, w, h = a.PhoneView("/home"), 390, 844
	}
	tt := ui.NewTester(view, w, h)
	frames(tt)
	return a, b, tt, &now
}

func frames(tt *ui.Tester) {
	for range 6 {
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
	}
}

// cardAt is a widget's card: the card is labelled with its name.
func cardAt(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(name)
	if !ok {
		t.Fatalf("no %q on the Overview: %q", name, tt.Texts())
	}
	return r
}

// cellRect is where a placement's card is on screen, measured from the
// Quota card (the one name the sidebar does not share), at 4,0 2×3 by
// default.
func cellRect(t *testing.T, tt *ui.Tester, pl grid.Placement) ui.Rect {
	t.Helper()
	q := cardAt(t, tt, "Quota")
	cw := (q.W - gap) / 2
	x0, y0 := q.X-4*(cw+gap), q.Y
	x, y, w, h := rect(pl, cw)
	return ui.Rect{X: x0 + x, Y: y0 + y, W: w, H: h}
}

// In edit mode a widget dragged onto one of its size swaps with it after
// the rest; letting go stores it; dragging back and letting go stores
// the default again; Escape mid-drag stores nothing.
func TestOverviewDragInEditMode(t *testing.T) {
	a, b, tt, now := overview(t, false)
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	q, n := cardAt(t, tt, "Quota"), cellRect(t, tt, placed(t, defaultDesk(), "needs"))
	dx := n.X - q.X
	if dx >= 0 {
		t.Fatalf("Needs you (%v) is not left of Quota (%v)", n, q)
	}
	drag := func(from ui.Rect, by float32, rest bool) {
		x, y := from.X+from.W/2, from.Y+from.H/2
		tt.Press(x, y)
		tt.Frame()
		for i := float32(1); i <= 8; i++ {
			tt.Move(x+by*i/8, y)
			tt.Frame()
		}
		if rest {
			// Not yet: the pointer has rested less than restFor.
			*now = now.Add(restFor / 2)
			tt.Frame()
			d := gridStateOf(a).drag
			if d == nil || placed(t, d.cur, "quota").X != placed(t, d.snap, "quota").X {
				t.Fatalf("the others moved before the rest: %+v", d)
			}
			*now = now.Add(restFor)
			tt.Frame()
			d = gridStateOf(a).drag
			if d == nil || placed(t, d.cur, "quota").X == placed(t, d.snap, "quota").X {
				t.Fatalf("the others did not move after the rest: %+v", d)
			}
		}
	}
	drag(q, dx, true)
	if b.Settings().Overview != nil {
		t.Fatal("stored before letting go")
	}
	tt.Release(q.X+q.W/2+dx, q.Y+q.H/2)
	frames(tt)
	o := b.Settings().Overview
	if o == nil {
		t.Fatal("nothing stored on letting go")
	}
	if qp, np := placed(t, o.Desk, "quota"), placed(t, o.Desk, "needs"); qp.X != 2 || np.X != 4 {
		t.Fatalf("after the drop: quota %+v needs %+v", qp, np)
	}
	noOverlap(t, o.Desk, deskCols)

	// Back again.
	q2 := cardAt(t, tt, "Quota")
	drag(q2, -dx, false)
	tt.Release(q2.X+q2.W/2-dx, q2.Y+q2.H/2)
	frames(tt)
	if qp, np := placed(t, b.Settings().Overview.Desk, "quota"), placed(t, b.Settings().Overview.Desk, "needs"); qp.X != 4 || np.X != 2 {
		t.Fatalf("after dragging back: quota %+v needs %+v", qp, np)
	}

	// Escape mid-drag: nothing changes.
	before := grid.Clone(b.Settings().Overview.Desk)
	q3 := cardAt(t, tt, "Quota")
	drag(q3, dx, true)
	tt.Key(0, ui.KeyEscape)
	tt.Release(q3.X+q3.W/2+dx, q3.Y+q3.H/2)
	frames(tt)
	if !slices.Equal(b.Settings().Overview.Desk, before) || gridStateOf(a).drag != nil {
		t.Fatalf("Escape kept the drag: %+v", b.Settings().Overview.Desk)
	}
}

// The corner resizes a widget; − removes one; the gallery adds one at
// the first free place; Reset brings the default back; Done leaves.
func TestOverviewEditResizeRemoveAdd(t *testing.T) {
	a, b, tt, _ := overview(t, false)
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	// Resize Deliverables (1×1 at 4,7) one column wider: Devices moves down.
	// The corner is the card's bottom right 22×22 (cardAt is the card:
	// it carries the widget's name).
	d := cellRect(t, tt, placed(t, defaultDesk(), "deliv"))
	corner := ui.Rect{X: d.X + d.W - 22, Y: d.Y + d.H - 22, W: 22, H: 22}
	x, y := corner.X+corner.W/2, corner.Y+corner.H/2
	tt.Press(x, y)
	tt.Frame()
	for i := float32(1); i <= 6; i++ {
		tt.Move(x+30*i, y)
		tt.Frame()
	}
	tt.Release(x+180, y)
	frames(tt)
	o := b.Settings().Overview
	if o == nil {
		t.Fatal("resize stored nothing")
	}
	if got := placed(t, o.Desk, "deliv"); got.W != 2 || got.H != 1 {
		t.Fatalf("Deliverables resized to %+v", got)
	}
	noOverlap(t, o.Desk, deskCols)

	// Remove one.
	n := len(o.Desk)
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if got := len(b.Settings().Overview.Desk); got != n-1 {
		t.Fatalf("after Remove: %d widgets, want %d", got, n-1)
	}
	noOverlap(t, b.Settings().Overview.Desk, deskCols)

	// Reset.
	if err := tt.Click("Reset to default"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if got := b.Settings().Overview.Desk; !slices.Equal(got, defaultDesk()) {
		t.Fatalf("after Reset: %+v", got)
	}

	// Add from the gallery at 1×1: the first free place.
	for _, l := range []string{"Add widget", "Board columns", "1×1", "Add to Overview"} {
		if err := tt.Click(l); err != nil {
			t.Fatalf("click %q: %v (%q)", l, err, tt.Texts())
		}
		frames(tt)
	}
	got := b.Settings().Overview.Desk
	if len(got) != len(defaultDesk())+1 {
		t.Fatalf("after Add: %+v", got)
	}
	add := got[slices.IndexFunc(got, func(p grid.Placement) bool { return p.Kind == "boardcols" })]
	wx, wy := grid.FirstFree(defaultDesk(), 1, 1, deskCols)
	if add.W != 1 || add.H != 1 || add.X != wx || add.Y != wy {
		t.Fatalf("added %+v, want 1×1 at %d,%d", add, wx, wy)
	}
	noOverlap(t, got, deskCols)

	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if gridStateOf(a).editing || tt.HasText("Add widget") {
		t.Fatal("Done left edit mode on")
	}
}

// A click on a widget outside edit mode goes to its page.
func TestOverviewClickGoesToPage(t *testing.T) {
	a, _, tt, _ := overview(t, false)
	r := cellRect(t, tt, placed(t, defaultDesk(), "devices"))
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt)
	if got := a.Router.Path(); got != "/devices" {
		t.Fatalf("a click on Devices went to %q", got)
	}
}

// sizeCase is the kind and size the test page draws.
var sizeCase struct {
	kind string
	w, h int
}

func init() {
	nui.Register(nui.PageDef{Head: "widgettest", Title: "Widget test", View: func(c *ui.Context, p *nui.Page) {
		w := p.Workspace()
		kind, ok := nui.WidgetKindOf(sizeCase.kind)
		if w == nil || !ok {
			return
		}
		ww, hh := float32(sizeCase.w)*178+float32(sizeCase.w-1)*gap, float32(sizeCase.h)*rowH+float32(sizeCase.h-1)*gap
		kit.WidgetCard(c).Size(ww, hh).Children(func() {
			kit.WidgetHead(c, kind.Icon, kind.Color, kind.Name(), countOf(kind, w), sizeCase.w > 1, extraOf(c, p, w, kind, sizeCase.w, sizeCase.h))
			ui.Column(c).Gap(6).Grow(1).MinHeight(0).MinWidth(0).Children(func() { kind.Draw(c, p, w, sizeCase.w, sizeCase.h) })
		})
	}})
}

// Every widget kind draws at every size it offers, on the sample
// workspace and on an empty one, with its name in its head.
func TestWidgetsDrawAtEverySize(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	kinds := nui.WidgetKinds()
	for _, want := range []string{"bot", "needs", "quota", "running", "routes", "org", "plan", "timeline", "deliv", "devices", "boardcols"} {
		if _, ok := nui.WidgetKindOf(want); !ok {
			t.Errorf("no widget kind %q", want)
		}
	}
	for _, sample := range []bool{true, false} {
		b := nui.NewSourceBackend(client.NewMock(!sample), nui.Platform{Sample: sample, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/widgettest", Sync: true})
		tt := ui.NewTester(a.View, 1440, 900)
		for _, kind := range kinds {
			for _, s := range kind.SizesOr() {
				t.Run(fmt.Sprintf("%v/%s/%dx%d", sample, kind.Kind, s[0], s[1]), func(t *testing.T) {
					sizeCase.kind, sizeCase.w, sizeCase.h = kind.Kind, s[0], s[1]
					tt.Frame()
					tt.Frame()
					if !tt.HasText(kind.Name()) {
						t.Errorf("no head %q: %q", kind.Name(), tt.Texts())
					}
				})
			}
		}
		a.Close()
		b.Close()
	}
}

// The phone's grid is two columns: every default widget is within them
// and none overlaps; edit mode works there too.
func TestOverviewPhone(t *testing.T) {
	_, b, tt, _ := overview(t, true)
	noOverlap(t, layoutOf(b.Settings(), true), phoneCols)
	for _, s := range []string{"Needs you", "Quota", "Edit"} {
		if !tt.HasText(s) {
			t.Errorf("no %q on the phone: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	o := b.Settings().Overview
	if o == nil || o.Desk != nil || len(o.Phone) != len(defaultPhone())-1 {
		t.Fatalf("phone remove stored %+v", o)
	}
	noOverlap(t, o.Phone, phoneCols)
}
