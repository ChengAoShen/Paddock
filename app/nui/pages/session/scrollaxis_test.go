package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// wideReply is an agent's reply with a table and a code block wider than
// the conversation, between paragraphs.
var wideReply = func() string {
	var b strings.Builder
	b.WriteString("Here is the comparison you asked for.\n\n|")
	for i := range 12 {
		fmt.Fprintf(&b, " Column %02d heading |", i+1)
	}
	b.WriteString("\n|" + strings.Repeat("---|", 12) + "\n")
	for r := range 4 {
		b.WriteString("|")
		for i := range 12 {
			fmt.Fprintf(&b, " r%d value %02d |", r+1, i+1)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nAnd the code:\n\n```go\nwideLine := " + strings.Repeat("abc ", 70) + "\n```\n\nThat is all.\n")
	return b.String()
}()

// wideConv opens a conversation whose last reply is wideReply, after
// enough said before it that it scrolls.
func wideConv(t *testing.T) (*nui.App, *ui.Tester) { return wideConvAt(t, 1440, "en") }

func wideConvAt(t *testing.T, width int, lang string) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = false
			at := d.Items[len(d.Items)-1].Time
			for i := range 6 {
				d.Items = append(d.Items, client.Item{ID: fmt.Sprintf("pad-%d", i), Kind: "agent", Time: at,
					Text: strings.Repeat(fmt.Sprintf("Padding paragraph %d. ", i), 30)})
			}
			d.Items = append(d.Items, client.Item{ID: "wide", Kind: "agent", Time: at, Text: wideReply})
		}}
	}, "/session/a-backend", false)
	if lang != "en" {
		nui.SetLang(lang)
		client.SetLanguage(lang, true)
		t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	}
	tt := window(t, a.View, float32(width), 900)
	for range 6 {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}
	return a, tt
}

func find(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q in %q", s, tt.Texts())
	}
	return r
}

// testGestures counts the gestures sent, to keep them apart (gesture).
var testGestures int

// gesture sends a touchpad's gesture with the pointer at (x, y): n events
// of dx, dy 16 ms apart, a frame after each, then a pause that ends it.
func gesture(tt *ui.Tester, x, y, dx, dy float32, n int) {
	// Every tester's clock starts at the same time: a gesture of a test
	// before could end where this one starts, and read as one with it.
	testGestures++
	tt.Advance(time.Duration(testGestures) * time.Second)
	tt.Frame()
	for range n {
		tt.Advance(16 * time.Millisecond)
		tt.Scroll(ui.Point{X: x, Y: y}, dx, dy)
		tt.Frame()
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
}

// In a conversation, a gesture up or down over a wide table or code block
// (with the bit of sideways motion a touchpad's has) scrolls the
// conversation and leaves the table where it was; a sideways one scrolls
// the table and not the conversation; neither leaves the page.
func TestConversationTableKeepsTheAxis(t *testing.T) {
	a, tt := wideConv(t)
	for _, c := range []struct{ target, probe string }{
		{"Column 01 heading", "Column 04 heading"},
		{"wideLine := " + strings.Repeat("abc ", 70), "wideLine := " + strings.Repeat("abc ", 70)},
	} {
		r := find(t, tt, c.target)
		x, y := r.X+20, r.Y+r.H/2
		probe := find(t, tt, c.probe)
		gesture(tt, x, y, 2, -10, 5) // up, toward older
		up := find(t, tt, c.probe)
		if up.X != probe.X {
			t.Errorf("%.12s: a gesture up moved it sideways: x %v, was %v", c.target, up.X, probe.X)
		}
		if up.Y < probe.Y+30 {
			t.Errorf("%.12s: a gesture up left the conversation: y %v, was %v", c.target, up.Y, probe.Y)
		}
		r = find(t, tt, c.target)
		x, y = r.X+20, r.Y+r.H/2
		gesture(tt, x, y, 25, -2, 5) // sideways, a bit up
		side := find(t, tt, c.probe)
		if side.Y != up.Y {
			t.Errorf("%.12s: a sideways gesture moved the conversation: y %v, was %v", c.target, side.Y, up.Y)
		}
		if side.X > up.X-5 || c.target != c.probe && side.X > up.X-90 {
			t.Errorf("%.12s: a sideways gesture left it: x %v, was %v", c.target, side.X, up.X)
		}
		gesture(tt, x, y, -25, 2, 5)
		if got := a.Router.Path(); got != "/session/a-backend" {
			t.Fatalf("%.12s: the gestures went to %s", c.target, got)
		}
	}
}

// The text of a table and of a code block is selected with the rest of
// the reply, and copied with it.
func TestConversationTableSelects(t *testing.T) {
	_, tt := wideConv(t)
	from := find(t, tt, "Here is the comparison you asked for.")
	to := find(t, tt, "That is all.")
	tt.Press(ui.Point{X: from.X + 1, Y: from.Y + from.H/2}, 0)
	for k := 1; k <= 8; k++ {
		f := float32(k) / 8
		tt.MoveTo(ui.Point{X: from.X + (to.X+to.W-1-from.X)*f, Y: from.Y + from.H/2 + (to.Y-from.Y)*f})
		tt.Frame()
	}
	tt.Release(ui.Point{X: to.X + to.W - 1, Y: to.Y + to.H/2})
	tt.Frame()
	tt.Key(ui.Super, ui.KeyC)
	tt.Frame()
	got := tt.Clipboard()
	for _, s := range []string{"comparison", "Column 01 heading", "r4 value 12", "wideLine", "That is all"} {
		if !strings.Contains(got, s) {
			t.Errorf("the copy has no %q: %q", s, got)
		}
	}
}

// In a row of columns wider than the window, a gesture up over a column's
// conversation scrolls that conversation, and over its message box moves
// nothing sideways; a sideways one scrolls the row.
func TestColumnsKeepTheAxis(t *testing.T) {
	a, tt := colApp(t, "/session/a-review")
	for _, id := range []string{"a-backend", "a-frontend", "a-lead"} {
		nui.OpenBeside(a, id)
		frames(tt, 5)
	}
	cs := columnsOf(a)
	frames(tt, 40)
	if cs.scroll.MaxX() <= 0 || cs.scroll.X() <= 0 {
		t.Fatalf("the row does not scroll: %v of %v", cs.scroll.X(), cs.scroll.MaxX())
	}
	x0 := cs.scroll.X()
	list := showing(t, a, "a-lead").list
	at := list.LayoutBounds()
	if !list.AtEnd() {
		t.Fatal("the conversation is not at its end")
	}
	gesture(tt, at.X+60, at.Y+at.H/2, -3, -12, 5)
	if cs.scroll.X() != x0 {
		t.Errorf("a gesture up over a conversation moved the row: %v, was %v", cs.scroll.X(), x0)
	}
	if list.AtEnd() {
		t.Error("a gesture up over a conversation left it at its end")
	}
	var box ui.Rect
	for _, x := range tt.AccessAll() {
		if x.Name == "Send a message" && x.Bounds.W > 0 && x.Bounds.X > box.X {
			box = x.Bounds
		}
	}
	if box.W == 0 {
		t.Fatal("no message box")
	}
	gesture(tt, box.X+30, box.Y+box.H/2, -3, -12, 5)
	if cs.scroll.X() != x0 {
		t.Errorf("a gesture up over the message box moved the row: %v, was %v", cs.scroll.X(), x0)
	}
	gesture(tt, box.X+30, box.Y+box.H/2, -30, 2, 5)
	if cs.scroll.X() > x0-100 {
		t.Errorf("a sideways gesture left the row at %v (was %v)", cs.scroll.X(), x0)
	}
	if got := a.Router.Path(); got != "/session/a-lead" {
		t.Fatalf("the gestures went to %s", got)
	}
}

// AXIS_SHOTS=<dir> saves the conversation with a wide table and code, in
// Chinese at 1440 and 1000 wide, as it opens and with the table scrolled
// sideways, for a person to look at.
func TestWideReplyShots(t *testing.T) {
	dir := os.Getenv("AXIS_SHOTS")
	if dir == "" {
		t.Skip("AXIS_SHOTS not set")
	}
	for _, w := range []int{1440, 1000} {
		_, tt := wideConvAt(t, w, "zh")
		nuitest.SavePNG(t, filepath.Join(dir, fmt.Sprintf("wide-reply-%d.png", w)), tt.Image())
		r := find(t, tt, "Column 01 heading")
		gesture(tt, r.X+20, r.Y+r.H/2, 40, 2, 6)
		nuitest.SavePNG(t, filepath.Join(dir, fmt.Sprintf("wide-reply-%d-scrolled.png", w)), tt.Image())
	}
}
