package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// selectShot saves the tester's picture as name in NUI_SHOTS, when set.
func selectShot(t *testing.T, tt *ui.Tester, name string) {
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
	}
}

// selectSheetHolds checks the Select text sheet is open over the page with
// the whole reply in its input.
func selectSheetHolds(t *testing.T, tt *ui.Tester, st *state, want string) {
	t.Helper()
	if !st.sel.open || st.sel.text != want {
		t.Fatalf("sheet open=%v text %q, want %q", st.sel.open, st.sel.text, want)
	}
	n, ok := tt.AccessByRole(ui.RoleTextField, "Reply text")
	if !ok {
		t.Fatalf("no reply input: %q", tt.Texts())
	}
	if n.Value != want {
		t.Errorf("input holds %q, want %q", n.Value, want)
	}
}

// On a phone a long press on a reply offers Select text, which opens the
// reply in an input a finger can drag a selection in; what is typed there
// does not stick.
func TestSelectTextFromReplyOnPhone(t *testing.T) {
	a, m := newAppOn(t, idle, "/session/a-backend", true)
	tt := ui.NewTester(a.PhoneView("/session/a-backend"), 402, 874)
	tt.Frame()
	r, ok := tt.Find(replyMsg)
	if !ok {
		t.Fatalf("no reply: %q", tt.Texts())
	}
	tt.FingerDown(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(700 * time.Millisecond)
	tt.Frame()
	tt.FingerUp(r.X+r.W/2, r.Y+r.H/2)
	frames(tt, 2)
	if err := tt.Click("Select text"); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	frames(tt, 2)
	var full string
	for _, it := range detail(t, m, "a-backend").Items {
		if it.Kind == "agent" && len(it.Text) >= len(replyMsg) && it.Text[:len(replyMsg)] == replyMsg {
			full = it.Text
		}
	}
	st := pageStateOf(a).states["a-backend"]
	selectSheetHolds(t, tt, st, full)
	selectShot(t, tt, "select-text-reply-"+nui.Lang())

	// Typing changes nothing.
	if err := tt.Click("Reply text"); err != nil {
		t.Fatal(err)
	}
	tt.Type("xyz")
	tt.Key(0, ui.KeyBackspace)
	frames(tt, 2)
	selectSheetHolds(t, tt, st, full)

	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if st.sel.open {
		t.Error("Close left the sheet open")
	}
}

// On a phone the side question is a sheet; its answer has Select text
// next to Copy; the select sheet opens over the side sheet, and closing it
// leaves the side sheet open.
func TestSelectTextFromSideAnswer(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", true)
	m.SetTurnTime(sideTime)
	tt := ui.NewTester(a.PhoneView("/session/a-lead"), 402, 874)
	tt.Frame()
	if err := tt.Click("Side question"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !pageStateOf(a).states["a-lead"].btw.open || !tt.HasText("Close side question") {
		t.Fatalf("no sheet: %q", tt.Texts())
	}
	if err := tt.Click("Ask a side question"); err != nil {
		t.Fatal(err)
	}
	tt.Type("is it stuck?")
	tt.Frame()
	if err := tt.Click("Ask"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	answer := agentText(sideAnswered(t, m, tt, "a-lead", 1))
	if !tt.HasText("is it stuck?") || !tt.HasText(strings.SplitN(answer, ".", 2)[0]) {
		t.Errorf("phone sheet: %q", tt.Texts())
	}
	if err := tt.Click("Select text"); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	frames(tt, 2)
	st := pageStateOf(a).states["a-lead"]
	selectSheetHolds(t, tt, st, answer)
	selectShot(t, tt, "select-text-side-"+nui.Lang())
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if st.sel.open || !st.btw.open {
		t.Errorf("after Close: select open %v, side open %v", st.sel.open, st.btw.open)
	}
}

// The sheet's input ends above the home indicator and the keyboard, on an
// iPhone 15 and an iPhone SE.
func TestSelectSheetAboveBottomInset(t *testing.T) {
	for _, sz := range [][4]int{{390, 844, 47, 34}, {390, 844, 47, 336}, {320, 568, 20, 0}, {320, 568, 20, 216}} {
		a, _ := newAppOn(t, idle, "/session/a-backend", true)
		tt := ui.NewTester(a.PhoneView("/session/a-backend"), sz[0], sz[1])
		tt.SetInsets(float32(sz[2]), 0, float32(sz[3]), 0)
		frames(tt, 3)
		openSelect(pageStateOf(a).states["a-backend"], replyMsg)
		frames(tt, 3)
		n, ok := tt.AccessByRole(ui.RoleTextField, "Reply text")
		if !ok {
			t.Fatalf("%v: no input: %q", sz, tt.Texts())
		}
		b := n.Bounds
		if end := b.Y + b.H; end > float32(sz[1]-sz[3]) || b.Y < float32(sz[2]) || b.H < 40 {
			t.Errorf("%v: input at %v, the room is %d..%d", sz, b, sz[2], sz[1]-sz[3])
		}
		if !tt.HasText("Copy all") {
			t.Errorf("%v: no header", sz)
		}
	}
}
