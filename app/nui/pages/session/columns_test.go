package session

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// colApp is newApp on a session, idle, in a 1440 wide window.
func colApp(t *testing.T, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := newAppOn(t, idle, start, false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	tt.Frame()
	return a, tt
}

// frames draws n frames 30ms apart (a glide's time passes).
func frames(tt *ui.Tester, n int) {
	for range n {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}
}

// Columns that do not fit at colMin scroll sideways; the focused one is
// scrolled fully into view, never left cut.
func TestFocusedColumnInView(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	for _, id := range []string{"a-backend", "a-frontend", "a-review"} {
		nui.OpenBeside(a, id)
		frames(tt, 20)
	}
	cs := columnsOf(a)
	inView := func() {
		t.Helper()
		frames(tt, 40)
		x := cs.scroll.X
		view := float32(1440 - nui.NavW - 3*nui.InsetPx)
		cw := colWidth(view, len(cs.ids))
		left := float32(cs.focus) * (cw + nui.Gap)
		if cs.scroll.MaxX <= 0 || left < x-1 || left+cw > x+view+1 {
			t.Fatalf("column %d (%v..%v) not in view at %v (+%v), max %v", cs.focus, left, left+cw, x, view, cs.scroll.MaxX)
		}
	}
	inView()
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	inView()
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	inView()
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	inView()
	tt.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	inView()
}

// wantCols checks the columns open and the focused one, which is the
// route's.
func wantCols(t *testing.T, a *nui.App, focus string, ids ...string) {
	t.Helper()
	cs := columnsOf(a)
	if !slices.Equal(cs.ids, ids) || cs.ids[cs.focus] != focus {
		t.Fatalf("columns %v focused %d, want %v focused %s", cs.ids, cs.focus, ids, focus)
	}
	if got := a.Router.Path(); got != "/session/"+focus {
		t.Fatalf("route %s, want the focused column's %s", got, focus)
	}
}

func navRow(tt *ui.Tester, name string) (ui.Rect, bool) {
	for _, x := range tt.AccessAll() {
		if x.Name == name && x.Bounds.X < nui.NavW {
			return x.Bounds, true
		}
	}
	return ui.Rect{}, false
}

// navRowAt is where the sidebar's tree has the row named name.
func navRowAt(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	if r, ok := navRow(tt, name); ok {
		return r
	}
	t.Fatalf("no %q row in the sidebar: %q", name, tt.Texts())
	return ui.Rect{}
}

// One conversation is the page as before: no second column, the
// conversation's panel from the sidebar to the window's right edge.
func TestOneColumnFillsTheArea(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	wantCols(t, a, "a-lead", "a-lead")
	r, ok := tt.Find("Side question")
	if !ok || r.X < 900 {
		t.Fatalf("the header's Side question is not at the right of a wide column: %v %v", r, ok)
	}
	// No agent tree column between the sidebar and the conversation.
	if n, ok := tt.Find("Coordinator"); !ok || n.X > nui.NavW+3*nui.InsetPx+80 {
		t.Fatalf("the header's name is not right after the sidebar: %v %v", n, ok)
	}
	for _, s := range []string{"This agent tree", "Agent tree", "Fold the agent tree · ⌥⌘T"} {
		if tt.HasText(s) {
			t.Errorf("%q is still on the page", s)
		}
	}
	if nui.CloseColumn(a) {
		t.Error("⌘W closed the only column (it hides the window)")
	}
}

// The hook (the Graph's ⌘-click) opens a column right of the focused one
// and focuses it; one already open is focused, not opened again.
func TestOpenBesideHook(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	nui.OpenBeside(a, "a-backend")
	frames(tt, 3)
	wantCols(t, a, "a-backend", "a-lead", "a-backend")
	if !tt.HasText("Coordinator") || !tt.HasText("Backend") {
		t.Fatalf("both conversations do not show: %q", tt.Texts())
	}
	nui.OpenBeside(a, "a-docs")
	frames(tt, 3)
	wantCols(t, a, "a-docs", "a-lead", "a-backend", "a-docs")
	nui.OpenBeside(a, "a-lead")
	frames(tt, 3)
	wantCols(t, a, "a-lead", "a-lead", "a-backend", "a-docs")
	// Beside the focused (first) one, not at the end.
	nui.OpenBeside(a, "a-ci")
	frames(tt, 3)
	wantCols(t, a, "a-ci", "a-lead", "a-ci", "a-backend", "a-docs")
}

// "Open beside" in a sidebar row's menu, and a ⌘-click on the row, open a
// column; a plain click replaces the focused column's conversation.
func TestOpenBesideMenuAndCmdClick(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	r := navRowAt(t, tt, "Backend")
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("Open beside"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	frames(tt, 3)
	wantCols(t, a, "a-backend", "a-lead", "a-backend")

	r = navRowAt(t, tt, "Security review")
	tt.ClickAtWith(ui.Cmd, r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 3)
	wantCols(t, a, "a-review", "a-lead", "a-backend", "a-review")

	r = navRowAt(t, tt, "Sign-in page")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 3)
	wantCols(t, a, "a-frontend", "a-lead", "a-backend", "a-frontend")
}

// A column's ⋯ has "Close this column" while more than one is open; it
// closes that column, focused or not.
func TestCloseColumnFromMenu(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(tt.Menu(), "Close this column") {
		t.Errorf("one column has Close: %q", tt.Menu())
	}
	tt.CloseMenu()
	nui.OpenBeside(a, "a-backend")
	nui.OpenBeside(a, "a-docs")
	frames(tt, 3)
	wantCols(t, a, "a-docs", "a-lead", "a-backend", "a-docs")
	closeColumnOf(a, "a-backend") // not the focused one
	frames(tt, 2)
	wantCols(t, a, "a-docs", "a-lead", "a-docs")
	var more []ui.Rect
	for _, x := range tt.AccessAll() {
		if x.Name == "More" && x.Bounds.X > nui.NavW && x.Bounds.Y < nui.BarH+64 { // the headers'
			more = append(more, x.Bounds)
		}
	}
	if len(more) != 2 {
		t.Fatalf("%d ⋯ buttons, want one a column", len(more))
	}
	r := more[0] // the first column's (not focused)
	// One click focuses the column and opens its ⋯ (the page is kept as
	// the route goes to the column's conversation).
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	wantCols(t, a, "a-lead", "a-lead", "a-docs")
	if err := tt.ChooseMenuItem("Close this column"); err != nil {
		t.Fatalf("one click did not open the unfocused column's ⋯: %v: %q", err, tt.Menu())
	}
	frames(tt, 3)
	wantCols(t, a, "a-docs", "a-docs")
}

// Columns that overflow leave at least a quarter of the next one in view,
// never a sliver.
func TestColumnWidthLeavesNoSliver(t *testing.T) {
	for _, area := range []float32{1196, 1100, 1064, 1300, 1600, 2400, 700} {
		for n := 2; n <= 6; n++ {
			cw := colWidth(area, n)
			if float32(n)*cw+float32(n-1)*nui.Gap <= area+1 {
				if cw < colMin {
					t.Errorf("%v/%d: %v, under colMin", area, n, cw)
				}
				continue
			}
			k := float32(int((area + nui.Gap) / (cw + nui.Gap)))
			if rest := area - k*(cw+nui.Gap); rest < cw/4-1 {
				t.Errorf("%v/%d: columns %v wide leave %v of the next", area, n, cw, rest)
			}
		}
	}
	// Two share a 1440 window.
	if cw := colWidth(1440-nui.NavW-3*nui.InsetPx, 2); cw < colMin || cw > 600 {
		t.Errorf("two at 1440: %v", cw)
	}
}

// ⌥⌘← and ⌥⌘→ move the focus, ⌘W closes the focused column, the next one
// taking the focus; with one left ⌘W is the window's again.
func TestColumnKeys(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	nui.OpenBeside(a, "a-backend")
	nui.OpenBeside(a, "a-docs")
	frames(tt, 3)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	frames(tt, 2)
	wantCols(t, a, "a-backend", "a-lead", "a-backend", "a-docs")
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft) // stays at the first
	frames(tt, 2)
	wantCols(t, a, "a-lead", "a-lead", "a-backend", "a-docs")
	tt.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	frames(tt, 2)
	wantCols(t, a, "a-backend", "a-lead", "a-backend", "a-docs")
	tt.Key(ui.Cmd, ui.KeyW)
	frames(tt, 2)
	wantCols(t, a, "a-docs", "a-lead", "a-docs")
	tt.Key(ui.Cmd, ui.KeyW)
	frames(tt, 2)
	wantCols(t, a, "a-lead", "a-lead")
	if nui.CloseColumn(a) {
		t.Error("⌘W closed the last column")
	}
}

// A press in a column focuses it.
func TestClickFocusesColumn(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	nui.OpenBeside(a, "a-backend")
	frames(tt, 3)
	r, ok := tt.Find("Coordinator · Passkey si…for the web app") // the lead names its team in a column
	if !ok {
		t.Fatalf("no Lead: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 3)
	wantCols(t, a, "a-lead", "a-lead", "a-backend")
}

// One click in an unfocused column's composer focuses the column and the
// field: what is typed next goes to that conversation.
func TestClickTypesInUnfocusedColumn(t *testing.T) {
	a, m := newAppOn(t, idle, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 2)
	nui.OpenBeside(a, "a-backend")
	frames(tt, 3)
	var field ui.Rect
	for _, x := range tt.AccessAll() {
		if x.Name == "Send a message" && (field.W == 0 || x.Bounds.X < field.X) {
			field = x.Bounds
		}
	}
	if field.W == 0 || field.X > 900 {
		t.Fatalf("no composer in the first column: %v", field)
	}
	n := len(detail(t, m, "a-lead").Items)
	tt.ClickAt(field.X+field.W/2, field.Y+field.H/2)
	tt.Frame()
	wantCols(t, a, "a-lead", "a-lead", "a-backend")
	tt.Type("Check the lock")
	tt.Key(0, ui.KeyEnter)
	frames(tt, 2)
	d := detail(t, m, "a-lead")
	if len(d.Items) != n+1 || d.Items[n].Text != "Check the lock" {
		t.Fatalf("not sent to the column clicked: %d items (had %d)", len(d.Items), n)
	}
}

// barRect is the scroll bar's track, found by its label.
func barRect(tt *ui.Tester) (ui.Rect, bool) {
	for _, x := range tt.AccessAll() {
		if x.Name == "Conversation columns" {
			return x.Bounds, true
		}
	}
	return ui.Rect{}, false
}

// Columns that fit show no scroll bar; past that the bar shows.
func TestColumnBarShowsOnOverflow(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	nui.OpenBeside(a, "a-backend")
	frames(tt, 5)
	if _, ok := barRect(tt); ok {
		t.Fatal("a bar with two columns that fit")
	}
	nui.OpenBeside(a, "a-frontend")
	frames(tt, 20)
	if _, ok := barRect(tt); !ok {
		t.Fatal("no bar with three columns")
	}
}

// A drag along the bar scrolls the row; a click on a segment focuses its
// column.
func TestColumnBarDragAndClick(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	for _, id := range []string{"a-backend", "a-frontend", "a-review"} {
		nui.OpenBeside(a, id)
		frames(tt, 5)
	}
	cs := columnsOf(a)
	frames(tt, 40)
	b, ok := barRect(tt)
	if !ok {
		t.Fatal("no bar")
	}
	y := b.Y + b.H/2
	// Focus is the last column: the row is at its end. Drag the thumb left.
	before := cs.scroll.X
	tt.Press(b.X+b.W-30, y)
	tt.Move(b.X+b.W-80, y)
	tt.Frame()
	tt.Move(b.X+b.W-150, y)
	tt.Frame()
	tt.Release(b.X+b.W-150, y)
	frames(tt, 3)
	if cs.scroll.X >= before-1 {
		t.Fatalf("dragging left left the offset at %v (was %v)", cs.scroll.X, before)
	}
	if cs.focus != 3 {
		t.Fatalf("a drag moved the focus to %d", cs.focus)
	}
	// A click on the first segment focuses it and glides it into view.
	tt.ClickAt(b.X+20, y)
	frames(tt, 40)
	wantCols(t, a, "a-lead", "a-lead", "a-backend", "a-frontend", "a-review")
	if cs.scroll.X > 1 {
		t.Fatalf("first column not in view: offset %v", cs.scroll.X)
	}
}

// ⌥⌘→ moves the thumb along with the row.
func TestColumnBarFollowsKeys(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	for _, id := range []string{"a-backend", "a-frontend", "a-review"} {
		nui.OpenBeside(a, id)
		frames(tt, 5)
	}
	cs := columnsOf(a)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
	frames(tt, 40)
	if cs.scroll.X > 1 {
		t.Fatalf("offset %v at the first column", cs.scroll.X)
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	tt.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	frames(tt, 40)
	if cs.scroll.MaxX <= 0 || cs.scroll.X < cs.scroll.MaxX-1 {
		t.Fatalf("offset %v of %v at the last column", cs.scroll.X, cs.scroll.MaxX)
	}
}

// colInView fails unless the focused column lies fully in the row's view.
func colInView(t *testing.T, tt *ui.Tester, cs *colState) {
	t.Helper()
	frames(tt, 40)
	view := float32(1440 - nui.NavW - 3*nui.InsetPx)
	cw := colWidth(view, len(cs.ids))
	left := float32(cs.focus) * (cw + nui.Gap)
	if x := cs.scroll.X; left < x-1 || left+cw > x+view+1 {
		t.Fatalf("focused column %d (%v..%v) not in view at %v (+%v)", cs.focus, left, left+cw, x, view)
	}
}

// With six columns open, whichever way a column is focused (a plain click
// on a sidebar row, open or not; the row scrolled away from the focused
// one first; a press in a column half in view), it is brought
// fully into view.
func TestFocusedColumnAlwaysInView(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	for _, id := range []string{"a-backend", "a-frontend", "a-review", "a-docs", "a-ci"} {
		nui.OpenBeside(a, id)
		frames(tt, 5)
	}
	cs := columnsOf(a)
	colInView(t, tt, cs)
	// The row scrolled to its start (the bar, the wheel) leaves the
	// focused last column out of view; a sidebar click on a conversation
	// not open replaces it, and it comes into view.
	cs.scroll.X = 0
	frames(tt, 5)
	r := navRowAt(t, tt, "Fix the flaky quota polling test")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	colInView(t, tt, cs)
	if got := cs.ids[cs.focus]; got != "a-flaky" {
		t.Fatalf("focused %s, want a-flaky", got)
	}
	// A sidebar click on an open column's conversation at the other end.
	r = navRowAt(t, tt, "Backend")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	colInView(t, tt, cs)
	// The focused column again, the row scrolled away from it.
	cs.scroll.X = cs.scroll.MaxX
	frames(tt, 5)
	r = navRowAt(t, tt, "Backend")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	colInView(t, tt, cs)
	// A press in a column only partly in view focuses it and shows it whole.
	view := float32(1440 - nui.NavW - 3*nui.InsetPx)
	cw := colWidth(view, len(cs.ids))
	cs.scroll.X = 2*(cw+nui.Gap) + cw/2 // column 2 half out on the left
	frames(tt, 5)
	tt.ClickAt(nui.NavW+3*nui.InsetPx+20, 400)
	frames(tt, 3)
	if cs.focus != 2 {
		t.Fatalf("the press focused column %d, want 2", cs.focus)
	}
	colInView(t, tt, cs)
}

// Columns of leads say whose team each is: a real row read "Lead" four
// times.
func TestColumnHeadersNameTheTeam(t *testing.T) {
	a, tt := colApp(t, "/session/a-docs")
	nui.OpenBeside(a, "a-lead")
	frames(tt, 5)
	for _, title := range []string{"Document the pool's quota windows", "Passkey sign-in for the web app"} {
		found := false
		for _, x := range tt.AccessAll() {
			if strings.HasPrefix(x.Name, "Coordinator · "+title[:8]) && x.Bounds.X > nui.NavW && x.Bounds.Y < nui.BarH+64 {
				found = true
			}
		}
		if !found {
			var head []string
			for _, x := range tt.AccessAll() {
				if x.Bounds.X > nui.NavW && x.Bounds.Y < nui.BarH+64 {
					head = append(head, x.Name)
				}
			}
			t.Errorf("no %q in a column's header: %q", title, head)
		}
	}
}

// A sideways wheel over a conversation scrolls the row of columns (the
// window took every sideways scroll for back and forward before).
func TestSidewaysWheelScrollsColumns(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	for _, id := range []string{"a-backend", "a-frontend", "a-review"} {
		nui.OpenBeside(a, id)
		frames(tt, 5)
	}
	cs := columnsOf(a)
	frames(tt, 40)
	before := cs.scroll.X
	tt.Wheel(800, 400, -300, 0)
	frames(tt, 5)
	if before < 300 || cs.scroll.X > before-299 {
		t.Fatalf("a sideways wheel left the row at %v (was %v)", cs.scroll.X, before)
	}
	if got := a.Router.Path(); got != "/session/a-review" {
		t.Fatalf("the wheel went back in the history: %s", got)
	}
}
