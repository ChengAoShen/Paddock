package home

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"
	"paddock/app/nui/nuitest"

	// The widget kinds the default layout places.
	_ "paddock/app/nui/pages/board"
	_ "paddock/app/nui/pages/deliverables"
	_ "paddock/app/nui/pages/devices"
	_ "paddock/app/nui/pages/plan"
	_ "paddock/app/nui/pages/quotas"
	_ "paddock/app/nui/pages/reports"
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
	c := cells{178, rowH}
	l := defaultDesk()
	start := placed(t, l, "quota") // 4,2,2,2
	d := &dragState{id: "quota", snap: grid.Clone(l), cur: grid.Clone(l), start: start, moved: true}
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

	// Two cells left: the needs widget's place (same size: they swap).
	d.dx = -2 * (c.w + gap)
	stepDrag(d, c, deskCols, t0)
	if !slices.Equal(d.cur, l) {
		t.Fatalf("moved before resting: %+v", d.cur)
	}
	stepDrag(d, c, deskCols, t0.Add(restFor-time.Millisecond))
	if !slices.Equal(d.cur, l) {
		t.Fatalf("moved at %v: %+v", restFor-time.Millisecond, d.cur)
	}
	stepDrag(d, c, deskCols, t0.Add(restFor))
	if q, n := placed(t, d.cur, "quota"), placed(t, d.cur, "needs"); q.X != 2 || q.Y != 2 || n.X != 4 || n.Y != 2 {
		t.Fatalf("after resting: quota %+v needs %+v", q, n)
	}
	noOverlap(t, d.cur, deskCols)

	// Passing over another cell without resting keeps the last layout.
	swapped := grid.Clone(d.cur)
	t1 := t0.Add(time.Second)
	d.dx, d.dy = -4*(c.w+gap), 3*(rowH+gap)
	stepDrag(d, c, deskCols, t1)
	stepDrag(d, c, deskCols, t1.Add(50*time.Millisecond))
	if !slices.Equal(d.cur, swapped) {
		t.Fatalf("a cell passed over moved the others: %+v", d.cur)
	}

	// Back where it began: after the rest, the layout it began with.
	t2 := t1.Add(time.Second)
	d.dx, d.dy = 0, 0
	stepDrag(d, c, deskCols, t2)
	stepDrag(d, c, deskCols, t2.Add(restFor))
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
	c := cells{178, rowH}
	l := legacyDesk()
	start := placed(t, l, "boardcols") // 4,7,1,1
	d := &dragState{id: "boardcols", resize: true, snap: grid.Clone(l), cur: grid.Clone(l), start: start, moved: true}
	d.dx, d.dy = 5*(c.w+gap), rowH+gap
	stepDrag(d, c, deskCols, time.Now())
	if got := placed(t, d.cur, "boardcols"); got.W != 2 || got.H != 2 || got.X != 4 || got.Y != 7 {
		t.Fatalf("resized to %+v, want 4,7 2×2 (clamped to the columns left)", got)
	}
	noOverlap(t, d.cur, deskCols)
}

// legacyDesk is the layout before 0.0.21's (what a person who arranged
// theirs may still have stored): Board columns and Devices are in it.
func legacyDesk() []grid.Placement {
	return []grid.Placement{
		at("bot", 0, 0, 2, 4), at("needs", 2, 0, 2, 3), at("quota", 4, 0, 2, 3),
		at("running", 2, 3, 2, 3), at("routes", 4, 3, 2, 2), at("org", 0, 4, 2, 3),
		at("plan", 4, 5, 2, 2), at("timeline", 0, 7, 4, 2), at("boardcols", 4, 7, 1, 1),
		at("devices", 5, 7, 1, 1),
	}
}

// overview is the Overview of the sample workspace at 1440×1400 (tall
// enough for every row), or in a phone, the jiggle frozen.
func overview(t *testing.T, phone bool) (*nui.App, *nui.SourceBackend, *ui.Tester) {
	t.Helper()
	a, b := nuitest.App(t, sample.New(false), "en", "/home")
	gridStateOf(a).noJiggle = true
	if phone {
		return a, b, nuitest.Window(t, a.PhoneView("/home"), 390, 844)
	}
	return a, b, nuitest.Window(t, a.View, 1440, 1400)
}

// settled lets what glides arrive.
func settled(tt *ui.Tester) { tt.Advance(time.Second) }

func click(t *testing.T, tt *ui.Tester, what ...string) {
	t.Helper()
	for _, s := range what {
		nuitest.Click(t, tt, s)
		settled(tt)
	}
}

// cardOf is widget kind's card: it is labelled with its name.
func cardOf(t *testing.T, tt *ui.Tester, kind string) ui.Rect {
	t.Helper()
	k, _ := nui.WidgetKindOf(kind)
	for _, x := range tt.AccessAll() {
		if x.Name == k.Name() && x.Bounds.X > nui.NavW && x.Bounds.H > 60 {
			return x.UnclippedBounds
		}
	}
	t.Fatalf("no %q on the Overview: %q", k.Name(), tt.Texts())
	return ui.Rect{}
}

func mid(r ui.Rect) ui.Point { return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2} }

// In edit mode a widget dragged onto one of its size swaps with it after
// the rest; letting go stores it; dragging back and letting go stores
// the default again; Escape mid-drag stores nothing.
func TestOverviewDragInEditMode(t *testing.T) {
	a, b, tt := overview(t, false)
	click(t, tt, "Edit")
	dx := cardOf(t, tt, "needs").X - cardOf(t, tt, "quota").X
	if dx >= 0 {
		t.Fatal("Needs you is not left of Quota")
	}
	at := func() (cur, snap int) {
		d := gridStateOf(a).drag.Peek()
		if d == nil {
			t.Fatal("no drag")
		}
		return placed(t, d.cur, "quota").X, placed(t, d.snap, "quota").X
	}
	drag := func(by float32, rest bool) ui.Point {
		from := mid(cardOf(t, tt, "quota"))
		tt.Press(from, 0)
		for i := float32(1); i <= 8; i++ {
			tt.MoveTo(ui.Point{X: from.X + by*i/8, Y: from.Y})
		}
		if c := cardOf(t, tt, "quota"); math.Abs(float64(mid(c).X-from.X-by)) > 1 {
			t.Errorf("the card is at %v, the pointer went by %v from %v", mid(c).X, by, from.X)
		}
		if rest {
			if cur, snap := at(); cur != snap {
				t.Fatal("the others moved before the rest")
			}
			tt.Advance(restFor)
			if cur, snap := at(); cur == snap {
				t.Fatal("the others did not move after the rest")
			}
		}
		return ui.Point{X: from.X + by, Y: from.Y}
	}
	desk := func() []grid.Placement {
		if o := b.Settings().Overview; o != nil {
			return o.Desk
		}
		return nil
	}
	end := drag(dx, true)
	if desk() != nil {
		t.Fatal("stored before letting go")
	}
	tt.Release(end)
	settled(tt)
	if q, n := placed(t, desk(), "quota"), placed(t, desk(), "needs"); q.X != 2 || n.X != 4 {
		t.Fatalf("after the drop: quota %+v needs %+v", q, n)
	}
	noOverlap(t, desk(), deskCols)

	// Back again.
	tt.Release(drag(-dx, false))
	settled(tt)
	if q, n := placed(t, desk(), "quota"), placed(t, desk(), "needs"); q.X != 4 || n.X != 2 {
		t.Fatalf("after dragging back: quota %+v needs %+v", q, n)
	}

	// A refresh of the workspace in the middle of a drag leaves it going;
	// Escape then ends it, and nothing changes.
	before := grid.Clone(desk())
	end = drag(dx, true)
	a.Refresh()
	nuitest.Settle(tt)
	if cur, snap := at(); cur == snap {
		t.Error("a refresh put the drag back")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(end)
	settled(tt)
	if !slices.Equal(desk(), before) || gridStateOf(a).drag.Peek() != nil {
		t.Fatalf("Escape kept the drag: %+v", desk())
	}
}

// The corner resizes a widget; − removes one; the gallery adds one at
// the first free place; Reset brings the default back; Done leaves.
func TestOverviewEditResizeRemoveAdd(t *testing.T) {
	a, b, tt := overview(t, false)
	a.SaveSettings(func(s *nui.Settings) { withLayout(s, false, legacyDesk()) })
	settled(tt)
	click(t, tt, "Edit")
	desk := func() []grid.Placement { return b.Settings().Overview.Desk }
	// Resize Board columns (1×1 at 4,7) one column wider: Devices moves down.
	r := cardOf(t, tt, "boardcols")
	from := ui.Point{X: r.X + r.W - 11, Y: r.Y + r.H - 11}
	tt.MoveTo(from)
	if tt.Cursor() != style.CursorResizeNWSE {
		t.Error("the corner does not show that it resizes")
	}
	tt.Drag(from, ui.Point{X: from.X + 180, Y: from.Y})
	settled(tt)
	if got := placed(t, desk(), "boardcols"); got.W != 2 || got.H != 1 {
		t.Fatalf("Board columns resized to %+v", got)
	}
	noOverlap(t, desk(), deskCols)

	n := len(desk())
	click(t, tt, "Remove")
	if got := len(desk()); got != n-1 {
		t.Fatalf("after Remove: %d widgets, want %d", got, n-1)
	}
	noOverlap(t, desk(), deskCols)

	click(t, tt, "Reset to default")
	if !slices.Equal(desk(), defaultDesk()) {
		t.Fatalf("after Reset: %+v", desk())
	}

	// Add from the gallery at 1×1: the first free place.
	click(t, tt, "Add widget", "Board columns", "1×1", "Add to Overview")
	got := desk()
	if len(got) != len(defaultDesk())+1 {
		t.Fatalf("after Add: %+v", got)
	}
	add := placed(t, got, "boardcols")
	if x, y := grid.FirstFree(defaultDesk(), 1, 1, deskCols); add.W != 1 || add.H != 1 || add.X != x || add.Y != y {
		t.Fatalf("added %+v, want 1×1 at %d,%d", add, x, y)
	}
	noOverlap(t, got, deskCols)

	click(t, tt, "Done")
	if gridStateOf(a).editing.Peek() || tt.HasText("Add widget") {
		t.Fatal("Done left edit mode on")
	}
}

// Outside edit mode only a widget's title row goes to its page (0.0.23,
// C11): a click elsewhere on the card stays on the Overview. In edit mode
// a click on it goes nowhere: it is a press that picks the card up and puts
// it back.
func TestOverviewClickGoesToPage(t *testing.T) {
	a, b, tt := overview(t, false)
	r := cardOf(t, tt, "running")
	title := ui.Point{X: r.X + 30, Y: r.Y + 22}
	tt.ClickAt(ui.Point{X: r.X + r.W - 6, Y: r.Y + r.H - 6}) // the card's bottom corner
	if got := a.Router.Path(); got != "/home" {
		t.Fatalf("a click on Running's card went to %q", got)
	}
	click(t, tt, "Edit")
	tt.ClickAt(title)
	settled(tt)
	plan := cardOf(t, tt, "plan")
	tt.ClickAt(ui.Point{X: plan.X + plan.W/2, Y: plan.Y + plan.H/2}) // its middle too
	settled(tt)
	if got := a.Router.Path(); got != "/home" || !gridStateOf(a).editing.Peek() || b.Settings().Overview != nil {
		t.Fatalf("a click in edit mode: at %q, stored %+v", got, b.Settings().Overview)
	}
	click(t, tt, "Done")
	tt.ClickAt(title) // its title: the icon and the name
	settled(tt)
	if got := a.Router.Path(); !strings.HasPrefix(got, "/board") {
		t.Fatalf("a click on Running's title went to %q", got)
	}
}

// The jiggle moves only in edit mode; at rest the Overview asks for no
// frame of its own but what works on it does.
func TestOverviewJiggles(t *testing.T) {
	a, _, tt := overview(t, false)
	gridStateOf(a).noJiggle = false
	if tt.Animating() {
		t.Error("something moves at rest")
	}
	click(t, tt, "Edit")
	if !tt.Animating() {
		t.Error("nothing jiggles in edit mode")
	}
	click(t, tt, "Done")
	if tt.Animating() {
		t.Error("it jiggles on after Done")
	}
}

// A refresh that changes nothing makes nothing on the Overview anew, and
// keeps what is typed to the Secretary.
func TestOverviewKeepsOverRefresh(t *testing.T) {
	a, _, tt := botOnHome(t)
	nuitest.Click(t, tt, "Say something, or assign a task…")
	tt.Type("half a sent")
	made := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - made; n != 0 {
		t.Errorf("a refresh made %d nodes", n)
	}
	tt.Type("ence")
	if got := homeState(a).comp.Text.Peek(); got != "half a sentence" {
		t.Errorf("the line says %q", got)
	}
}

// sizeCase is the kind, size and cell width the test page draws.
type sizeCase struct {
	kind  string
	w, h  int
	cellW float32
}

var drawn = ui.NewSignal(sizeCase{})

func init() {
	nui.Register(nui.PageDef{Head: "widgettest", Title: "Widget test", View: func(p *nui.Page) {
		ui.Show(func() bool { return p.Workspace() != nil }, func() {
			ui.DynamicOn(drawn.Get, func(c sizeCase) {
				kind, ok := nui.WidgetKindOf(c.kind)
				if !ok {
					return
				}
				r := cells{c.cellW, rowH}.rect(grid.Placement{W: c.w, H: c.h})
				kit.WidgetCard().Style(style.Width(r.W), style.Height(r.H)).Children(func() { widget(p, kind, c.w, c.h, c.h) })
			})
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

// Every widget kind draws at every size it offers, at a computer's cell
// (six columns) and a phone's (two, the sizes that fit), with its name in
// its head: on the sample workspace with the Bot off (the default), the
// Bot on, no subscription, and an empty workspace.
func TestWidgetsDrawAtEverySize(t *testing.T) {
	kinds := nui.WidgetKinds()
	for _, want := range []string{"bot", "needs", "quota", "running", "routes", "org", "plan", "timeline", "deliv", "devices", "boardcols", "reports"} {
		if _, ok := nui.WidgetKindOf(want); !ok {
			t.Errorf("no widget kind %q", want)
		}
	}
	variants := map[string]variantSource{
		"bot-off": {}, "bot-on": {botOn: true}, "no-subs": {noSubs: true}, "empty": {empty: true},
	}
	for name, v := range variants {
		v.Mock = sample.New(false)
		a, _ := nuitest.App(t, v, "en", "/widgettest")
		for _, phone := range []bool{false, true} {
			view, width, cell, cols := a.View, float32(1440), float32(178), deskCols
			if phone {
				view, width, cell, cols = a.PhoneView("/widgettest"), 390, 165, phoneCols
			}
			tt := nuitest.Window(t, view, width, 900)
			for _, kind := range kinds {
				for _, s := range kind.SizesOr() {
					if s[0] > cols {
						continue
					}
					t.Run(fmt.Sprintf("%s/%v/%s/%dx%d", name, phone, kind.Kind, s[0], s[1]), func(t *testing.T) {
						drawn.Set(sizeCase{kind.Kind, s[0], s[1], cell})
						nuitest.Settle(tt)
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
		a, _ := nuitest.App(t, c.src, "en", "/home")
		tt := nuitest.Window(t, a.View, 1440, 1400)
		nuitest.Gone(t, tt, "Say something, or assign a task…")
		r := cardOf(t, tt, "bot")
		for _, x := range tt.AccessAll() { // the sidebar's row has the button too
			if x.Name == c.label && x.Role == ui.RoleButton && x.Bounds.X > r.X {
				tt.ClickAt(mid(x.Bounds))
				break
			}
		}
		if got := a.Router.Path(); got != c.route {
			t.Errorf("%s went to %q, want %q", c.label, got, c.route)
		}
	}
}

// Organization sits in its cell (cols 3–4, under Needs you: two rows
// down) and counts the busiest project's members.
func TestOverviewOrgInItsCell(t *testing.T) {
	_, _, tt := overview(t, false)
	n, org := cardOf(t, tt, "needs"), cardOf(t, tt, "org")
	if want := n.Y + n.H + gap; math.Abs(float64(org.Y-want)) > 0.5 || org.X != n.X {
		t.Errorf("Organization at %.0f,%.0f, want %.0f,%.0f", org.X, org.Y, n.X, want)
	}
	nuitest.Want(t, tt, "members")
}
