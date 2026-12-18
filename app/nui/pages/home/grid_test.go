package home

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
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
	start := placed(t, l, "quota") // 4,2,2,2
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
	if q, n := placed(t, d.cur, "quota"), placed(t, d.cur, "needs"); q.X != 2 || q.Y != 2 || n.X != 4 || n.Y != 2 {
		t.Fatalf("after resting: quota %+v needs %+v", q, n)
	}
	noOverlap(t, d.cur, deskCols)

	// Passing over another cell without resting keeps the last layout.
	swapped := grid.Clone(d.cur)
	t1 := t0.Add(time.Second)
	rowUnit = 0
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
	l := legacyDesk()
	start := placed(t, l, "deliv") // 4,7,1,1
	d := &dragState{id: "deliv", resize: true, snap: grid.Clone(l), cur: grid.Clone(l), start: start, moved: true}
	rowUnit = 0
	d.dx, d.dy = 5*(cw+gap), rowH+gap
	stepDrag(d, cw, deskCols, time.Now())
	if got := placed(t, d.cur, "deliv"); got.W != 2 || got.H != 2 || got.X != 4 || got.Y != 7 {
		t.Fatalf("resized to %+v, want 4,7 2×2 (clamped to the columns left)", got)
	}
	noOverlap(t, d.cur, deskCols)
}

// legacyDesk is the layout before 0.0.21's (what a person who arranged
// theirs may still have stored): Deliverables and Devices are in it.
func legacyDesk() []grid.Placement {
	return []grid.Placement{
		at("bot", 0, 0, 2, 4), at("needs", 2, 0, 2, 3), at("quota", 4, 0, 2, 3),
		at("running", 2, 3, 2, 3), at("routes", 4, 3, 2, 2), at("org", 0, 4, 2, 3),
		at("plan", 4, 5, 2, 2), at("timeline", 0, 7, 4, 2), at("deliv", 4, 7, 1, 1),
		at("devices", 5, 7, 1, 1),
	}
}

// overview is the Overview of the sample workspace at 1440×1400, the
// jiggle frozen and the drag's clock the test's.
func overview(t *testing.T, phone bool) (*nui.App, *nui.SourceBackend, *ui.Tester, *time.Time) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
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
	// The Secretary Bot is two columns wide at the grid's top left in
	// the default layout and the legacy one alike.
	q := cardAt(t, tt, "Secretary Bot")
	cw := (q.W - gap) / 2
	x0, y0 := q.X, q.Y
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
	// A stored layout with Deliverables and Devices in it.
	st := b.Settings()
	withLayout(&st, false, legacyDesk())
	b.SaveSettings(st)
	frames(tt)
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	// Resize Deliverables (1×1 at 4,7) one column wider: Devices moves down.
	// The corner is the card's bottom right 22×22 (cardAt is the card:
	// it carries the widget's name).
	d := cellRect(t, tt, placed(t, legacyDesk(), "deliv"))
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

// Outside edit mode only a widget's title row goes to its page (0.0.23,
// C11): a click elsewhere on the card stays on the Overview.
func TestOverviewClickGoesToPage(t *testing.T) {
	a, _, tt, _ := overview(t, false)
	r := cellRect(t, tt, placed(t, defaultDesk(), "plan"))
	tt.ClickAt(r.X+r.W-6, r.Y+r.H-6) // the card's bottom corner
	frames(tt)
	if got := a.Router.Path(); got != "/home" {
		t.Fatalf("a click on Plan's card went to %q", got)
	}
	tt.ClickAt(r.X+30, r.Y+22) // its title: the icon and the name
	frames(tt)
	if got := a.Router.Path(); !strings.HasPrefix(got, "/plan") {
		t.Fatalf("a click on Plan's title went to %q", got)
	}
}

// In edit mode a click on a widget does not go to its page: it is a
// press that picks the card up and puts it back.
func TestOverviewEditClickStays(t *testing.T) {
	a, b, tt, _ := overview(t, false)
	if err := tt.Click("Edit"); err != nil {
		t.Fatal(err)
	}
	frames(tt)
	r := cellRect(t, tt, placed(t, defaultDesk(), "plan"))
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt)
	if got := a.Router.Path(); got != "/home" {
		t.Fatalf("a click in edit mode went to %q", got)
	}
	if !gridStateOf(a).editing || b.Settings().Overview != nil {
		t.Fatalf("editing %v, stored %+v", gridStateOf(a).editing, b.Settings().Overview)
	}
}

// sizeCase is the kind, size and cell width the test page draws.
var sizeCase struct {
	kind  string
	w, h  int
	cellW float32
}

func init() {
	nui.Register(nui.PageDef{Head: "widgettest", Title: "Widget test", View: func(c *ui.Context, p *nui.Page) {
		w := p.Workspace()
		kind, ok := nui.WidgetKindOf(sizeCase.kind)
		if w == nil || !ok {
			return
		}
		ww, hh := float32(sizeCase.w)*sizeCase.cellW+float32(sizeCase.w-1)*gap, float32(sizeCase.h)*unit()+float32(sizeCase.h-1)*gap
		kit.WidgetCard(c).Size(ww, hh).Children(func() {
			kit.WidgetHead(c, kind.Icon, kind.Color, kind.Name(), countOf(kind, w), sizeCase.w > 1, extraOf(c, p, w, kind, sizeCase.w, sizeCase.h))
			ui.Column(c).Gap(6).Grow(1).MinHeight(0).MinWidth(0).Children(func() { kind.Draw(c, p, w, sizeCase.w, sizeCase.h) })
		})
	}})
}

// variantSource is the sample workspace with the Secretary Bot on or off
// and with or without subscription accounts.
type variantSource struct {
	*sample.Mock
	botOn, noSubs, empty bool
}

func (s variantSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err != nil {
		return nil, err
	}
	if s.noSubs {
		w.Accounts = slices.DeleteFunc(w.Accounts, func(a client.Account) bool { return a.BillsPlan() })
	}
	if s.empty {
		w.Tasks, w.Agents, w.Attention, w.Deliverables, w.Events, w.Workflows, w.Accounts, w.Devices = nil, nil, nil, nil, nil, nil, nil, nil
	}
	if w.Secretary != nil {
		sec := *w.Secretary
		sec.Enabled = s.botOn
		if s.botOn {
			sec.Last = "Morning. Three teams finished overnight; two wait for you."
		}
		w.Secretary = &sec
	}
	return w, nil
}

func variantApp(t *testing.T, src variantSource, start string) (*nui.App, *nui.SourceBackend) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	return a, b
}

// Every widget kind draws at every size it offers, at a computer's cell
// (six columns) and a phone's (two, the sizes that fit), with its name in
// its head: on the sample workspace with the Bot off (the default), the
// Bot on, no subscription, and an empty workspace.
func TestWidgetsDrawAtEverySize(t *testing.T) {
	kinds := nui.WidgetKinds()
	for _, want := range []string{"bot", "needs", "quota", "running", "routes", "org", "plan", "timeline", "deliv", "devices", "boardcols"} {
		if _, ok := nui.WidgetKindOf(want); !ok {
			t.Errorf("no widget kind %q", want)
		}
	}
	variants := map[string]variantSource{
		"bot-off": {}, "bot-on": {botOn: true}, "no-subs": {noSubs: true}, "empty": {empty: true},
	}
	for name, v := range variants {
		v.Mock = sample.New(false)
		a, _ := variantApp(t, v, "/widgettest")
		for _, phone := range []bool{false, true} {
			view, width, cell, cols := a.View, 1440, float32(178), deskCols
			if phone {
				view, width, cell, cols = a.PhoneView("/widgettest"), 390, 165, phoneCols
			}
			tt := ui.NewTester(view, width, 900)
			for _, kind := range kinds {
				for _, s := range kind.SizesOr() {
					if s[0] > cols {
						continue
					}
					t.Run(fmt.Sprintf("%s/%v/%s/%dx%d", name, phone, kind.Kind, s[0], s[1]), func(t *testing.T) {
						sizeCase.kind, sizeCase.w, sizeCase.h, sizeCase.cellW = kind.Kind, s[0], s[1], cell
						tt.Frame()
						tt.Frame()
						if !tt.HasText(kind.Name()) {
							t.Errorf("no head %q: %q", kind.Name(), tt.Texts())
						}
						if kind.Kind != "bot" {
							return
						}
						// The Bot off (SPEC §8): the button that leads to
						// turning it on.
						switch {
						case v.botOn:
							if tt.HasText("Not on") {
								t.Errorf("Bot on shows Not on: %q", tt.Texts())
							}
						case v.noSubs || v.empty:
							if !tt.HasText("Add an account") || tt.HasText("Turn it on") {
								t.Errorf("no subscription: want Add an account only: %q", tt.Texts())
							}
						default:
							if !tt.HasText("Turn it on") || tt.HasText("Add an account") {
								t.Errorf("with a subscription: want Turn on only: %q", tt.Texts())
							}
						}
						if !v.botOn {
							// Not said beside the button that turns it on
							// (没打开 by 打开).
							for _, x := range tt.AccessAll() {
								if strings.HasPrefix(x.Name, "Not on") && (phone || x.Bounds.X > nui.NavW) {
									t.Errorf("Not on in the widget: %q", tt.Texts())
									break
								}
							}
						}
					})
				}
			}
		}
	}
}

// The off Bot's button goes to Settings › Secretary Bot with a
// subscription, to the quotas page without one; the line to the Bot is
// gone while it is off.
func TestBotOffButton(t *testing.T) {
	for _, c := range []struct {
		src          variantSource
		label, route string
	}{
		{variantSource{}, "Turn it on", "/settings"},
		{variantSource{noSubs: true}, "Add an account", "/quotas"},
	} {
		c.src.Mock = sample.New(false)
		a, _ := variantApp(t, c.src, "/home")
		tt := ui.NewTester(a.View, 1440, 1400)
		frames(tt)
		if tt.HasText("Say something, or assign a task…") {
			t.Errorf("off Bot: %q", tt.Texts())
		}
		if err := tt.Click(c.label); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		frames(tt)
		if got := a.Router.Path(); got != c.route {
			t.Errorf("%s went to %q, want %q", c.label, got, c.route)
		}
	}
}

// Organization sits in its cell (cols 3–4, under Needs you: two rows
// down) and shows the busiest project by default.
func TestOverviewIdleBotAndOrg(t *testing.T) {
	_, _, tt, _ := overview(t, false)
	q := cardAt(t, tt, "Quota")
	org := cellRect(t, tt, placed(t, defaultDesk(), "org"))
	if want := q.Y + 2*(unit()+gap); math.Abs(float64(org.Y-want)) > 0.5 {
		t.Errorf("Organization at y %.0f, want %.0f", org.Y, want)
	}
	o, ok := tt.Find("Organization")
	if !ok || o.Y < org.Y-1 || o.Y > org.Y+40 {
		t.Errorf("Organization's head at %v, its cell at %v", o, org)
	}
	if !tt.HasText("Paddock") {
		t.Errorf("the organization widget does not show the busiest project: %q", tt.Texts())
	}
}
