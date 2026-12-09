package session

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// colApp is newApp on a session, idle, with the tree unfolded, in a 1440
// wide window.
func colApp(t *testing.T, start string) (*nui.App, *ui.Tester) {
	t.Helper()
	treeRail, railLoaded = false, false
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
		view := 1440 - nui.NavW - 3*nui.InsetPx - treeW - nui.Gap
		left := float32(cs.focus) * (colMin + nui.Gap)
		if cs.scroll.MaxX <= 0 || left < x-1 || left+colMin > x+float32(view)+1 {
			t.Fatalf("column %d (%v..%v) not in view at %v (+%d), max %v", cs.focus, left, left+colMin, x, view, cs.scroll.MaxX)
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

// headerOf is where the header of the conversation of agent role shows:
// the bounds of its name.
func treeRowAt(t *testing.T, tt *ui.Tester, prefix string) ui.Rect {
	t.Helper()
	for _, x := range tt.AccessAll() {
		if strings.HasPrefix(x.Name, prefix) && x.Bounds.X > 200 {
			return x.Bounds
		}
	}
	t.Fatalf("no %q row: %q", prefix, tt.Texts())
	return ui.Rect{}
}

// One conversation is the page as before: no second column, the
// conversation's panel to the window's right edge.
func TestOneColumnFillsTheArea(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	wantCols(t, a, "a-lead", "a-lead")
	r, ok := tt.Find("Split")
	if !ok || r.X < 900 {
		t.Fatalf("the header's Split is not at the right of a wide column: %v %v", r, ok)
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
	// The tree marks the focused column's agent.
	if !tt.HasText("Current conversation") {
		t.Errorf("no current row in the tree: %q", tt.Texts())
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

// "Open beside" in a row's menu, and a ⌘-click on the tree's row, open a
// column; a plain click replaces the focused column's conversation.
func TestOpenBesideMenuAndCmdClick(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	r := treeRowAt(t, tt, "Backend · Codex")
	tt.RightClickAt(r.X+r.W/3, r.Y+r.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("Open beside"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	frames(tt, 3)
	wantCols(t, a, "a-backend", "a-lead", "a-backend")

	r = treeRowAt(t, tt, "Security review · OpenCode")
	tt.ClickAtWith(ui.Cmd, r.X+r.W/3, r.Y+r.H/2)
	frames(tt, 3)
	wantCols(t, a, "a-review", "a-lead", "a-backend", "a-review")

	r = treeRowAt(t, tt, "Sign-in page · Antigravity CLI")
	tt.ClickAt(r.X+r.W/3, r.Y+r.H/2)
	frames(tt, 3)
	wantCols(t, a, "a-frontend", "a-lead", "a-backend", "a-frontend")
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
	r, ok := tt.Find("Coordinator")
	if !ok {
		t.Fatalf("no Lead: %q", tt.Texts())
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 3)
	wantCols(t, a, "a-lead", "a-lead", "a-backend")
}

// The tree folds to a rail of marks and back, by its button and ⌥⌘T; a
// click on the rail opens the agent's conversation.
func TestTreeRail(t *testing.T) {
	a, tt := colApp(t, "/session/a-lead")
	if err := tt.Click("Fold the agent tree · ⌥⌘T"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !treeRail || tt.HasText("This agent tree") {
		t.Fatalf("not folded: %v %q", treeRail, tt.Texts())
	}
	var saved bool
	if !a.LoadPref(railKey, &saved) || !saved {
		t.Error("the choice is not kept")
	}
	if err := tt.Click("Backend · Codex"); err != nil {
		t.Fatalf("no rail row: %v", err)
	}
	frames(tt, 3)
	wantCols(t, a, "a-backend", "a-backend")
	tt.Key(ui.Cmd|ui.Alt, ui.KeyT)
	frames(tt, 2)
	if treeRail || !tt.HasText("This agent tree") {
		t.Fatalf("not unfolded: %v", treeRail)
	}
}

// Pictures in Chinese for a look (COL_SHOTS=dir): one column, two in a
// 1440 window, four scrolled, the rail with two.
func TestColumnShots(t *testing.T) {
	dir := os.Getenv("COL_SHOTS")
	if dir == "" {
		t.Skip("COL_SHOTS not set")
	}
	for _, s := range []struct {
		name string
		w    int
		open []string
		rail bool
	}{
		{"one", 1440, nil, false},
		{"two", 1440, []string{"a-backend"}, false},
		{"four", 1440, []string{"a-backend", "a-frontend", "a-review"}, false},
		{"rail-two", 1440, []string{"a-backend"}, true},
		{"two-wide", 1920, []string{"a-backend"}, false},
	} {
		t.Run(s.name, func(t *testing.T) {
			a, _ := colApp(t, "/session/a-lead")
			nui.SetLang("zh")
			client.Language, client.EnglishRoles = "zh", false
			t.Cleanup(func() { nui.SetLang("en"); client.Language, client.EnglishRoles = "en", true })
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			treeRail = s.rail
			tt := ui.NewTester(a.View, s.w, 900)
			tt.SetScale(2)
			frames(tt, 3)
			for _, id := range s.open {
				nui.OpenBeside(a, id)
				frames(tt, 3)
			}
			if s.name == "four" {
				// Focus the second: the row scrolls back, the last cut.
				tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
				tt.Key(ui.Cmd|ui.Alt, ui.KeyLeft)
				frames(tt, 30)
			}
			frames(tt, 4)
			f, err := os.Create(filepath.Join(dir, "columns-"+s.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
