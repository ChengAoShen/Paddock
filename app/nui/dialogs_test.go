package nui

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var outside = ui.Point{X: 5, Y: 5}

func guardTester(open *ui.Signal[bool], opts ...DialogOpt) *ui.Tester {
	SetLang("en")
	tt := ui.NewTester(func() {
		ui.Text("Page")
		Modal(open, "Add", 400, func(func()) { TextBox(ui.NewSignal(""), "Typed") }, nil, opts...)
	}, 800, 600)
	tt.Frame()
	return tt
}

func TestOutsideClickClosesPlainDialog(t *testing.T) {
	open := ui.NewSignal(true)
	guardTester(open).ClickAt(outside)
	if open.Peek() {
		t.Fatal("a click outside did not close an idle dialog")
	}
}

func TestActivatingClickKeepsDialog(t *testing.T) {
	open := ui.NewSignal(true)
	tt := guardTester(open)
	tt.SetWindowActive(false)
	tt.Frame()
	tt.SetWindowActive(true)
	tt.ClickAt(outside)
	if !open.Peek() {
		t.Fatal("the click that activated the window closed the dialog")
	}
	tt.Advance(activationGrace + 100*time.Millisecond)
	tt.ClickAt(outside)
	if open.Peek() {
		t.Fatal("a later click outside did not close the dialog")
	}
}

// A click outside a dialog with work in it leaves it as it was, what was
// typed in it too; Escape and Close close it.
func TestBusyDialogIgnoresOutsideClick(t *testing.T) {
	open := ui.NewSignal(true)
	tt := guardTester(open, Busy(true))
	if err := tt.Click("Typed"); err != nil {
		t.Fatal(err)
	}
	tt.Type("half a word")
	made := tt.Stats().Made
	tt.ClickAt(outside)
	if !open.Peek() || !tt.HasText("half a word") || tt.Stats().Made != made {
		t.Fatalf("a click outside a busy dialog: open %v, %d nodes made anew, %q", open.Peek(), tt.Stats().Made-made, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if open.Peek() {
		t.Fatal("Escape did not close a busy dialog")
	}
	open.Set(true)
	tt.Frame()
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	if open.Peek() {
		t.Fatal("Close did not close a busy dialog")
	}
}

// Escape in a busy dialog that asks calls the question and leaves it; a
// locked one has no Close button and Escape only asks.
func TestBusyDialogEscape(t *testing.T) {
	asked := 0
	open := ui.NewSignal(true)
	tt := guardTester(open, Busy(true), EscapeAsks(func() { asked++ }))
	tt.Key(0, ui.KeyEscape)
	if !open.Peek() || asked != 1 {
		t.Fatalf("open %v, asked %d", open.Peek(), asked)
	}
	open = ui.NewSignal(true)
	tt = guardTester(open, Locked(true))
	tt.Key(0, ui.KeyEscape)
	tt.ClickAt(outside)
	if !open.Peek() || tt.HasText("Close") {
		t.Fatalf("a locked dialog: open %v, %q", open.Peek(), tt.Texts())
	}
}

// At a phone's width a sheet's foot stays above what the system draws over
// the window's bottom (the tab bar, the home indicator): its button ends
// above the bottom inset.
func TestPhoneSheetAboveTabBar(t *testing.T) {
	SetLang("en")
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		Modal(open, "Add", 520, func(func()) { ui.Text("Body") }, func(func()) { Btn("Go on", "", BtnPrimary, BtnMd) })
	}, 402, 874)
	tt.SetInsets(62, 0, 83, 0)
	tt.Frame()
	b, ok := tt.AccessByRole(ui.RoleButton, "Go on")
	if !ok {
		t.Fatalf("no button in %q", tt.Texts())
	}
	if bottom := b.Bounds.Y + b.Bounds.H; bottom > 874-83 {
		t.Errorf("the sheet's button ends at %v, under the bottom inset (from %v)", bottom, 874-83)
	}
}

// A phone's sheet closes with a swipe down from its top edge; a short one
// lets it go back, and a busy one stays.
func TestSheetSwipeCloses(t *testing.T) {
	SetLang("en")
	for _, tc := range []struct {
		name  string
		by    float32
		busy  bool
		stays bool
	}{{"far", 140, false, false}, {"short", 30, false, true}, {"busy", 140, true, true}} {
		open := ui.NewSignal(true)
		tt := ui.NewTester(func() {
			Modal(open, "Add", 520, func(func()) { ui.Box().Style(s.Height(300)) }, nil, Busy(tc.busy))
		}, 402, 874)
		tt.Frame()
		grip, ok := tt.Find("Drag down to close")
		if !ok {
			t.Fatal("no grip")
		}
		at := ui.Point{X: 200, Y: grip.Y + 6}
		tt.Press(at, 0)
		for i := range 10 {
			tt.Advance(50 * time.Millisecond)
			tt.MoveTo(ui.Point{X: 200, Y: at.Y + tc.by*float32(i+1)/10})
		}
		if moved, _ := tt.Find("Drag down to close"); moved.Y < grip.Y+tc.by-2 {
			t.Errorf("%s: the sheet is at %v, not under the finger (from %v)", tc.name, moved.Y, grip.Y)
		}
		tt.Release(ui.Point{X: 200, Y: at.Y + tc.by})
		if open.Peek() != tc.stays {
			t.Errorf("%s: open %v", tc.name, open.Peek())
		}
		if back, ok := tt.Find("Drag down to close"); tc.stays && (!ok || back.Y != grip.Y) {
			t.Errorf("%s: the sheet did not go back: %v", tc.name, back)
		}
	}
}

// menuWindow is a window with a ⋯ near its top and a row under it with a
// right-click menu.
func menuWindow(w, h float32, chose *string) *ui.Tester {
	items := func(m *Menu) {
		m.Group("Open")
		m.Item("Rename…").OnClick(func() { *chose = "rename" })
		m.Submenu("Move to", func(m *Menu) {
			m.Item("Archive").OnClick(func() { *chose = "archive" })
		})
		m.Item("Not now").Disabled(true).OnClick(func() { *chose = "disabled" })
		m.Group("Danger")
		m.Item("Delete…").Danger().OnClick(func() { *chose = "delete" })
	}
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(10)).Children(func() {
			MenuButton(IconBtn("more", "More", 14), items)
			ContextMenu(ui.Text("A row"), items)
		})
	}, w, h)
	tt.Frame()
	return tt
}

// On a phone every ⋯ and right-click menu is a sheet from the bottom of
// the window (SPEC §9), keeping its items and groups; on a computer it
// stays by its button.
func TestMenusAreSheetsOnPhone(t *testing.T) {
	SetLang("en")
	chose := ""
	for name, open := range map[string]func(tt *ui.Tester) error{
		"More":  func(tt *ui.Tester) error { return tt.Click("More") },
		"A row": func(tt *ui.Tester) error { return tt.RightClick("A row") },
	} {
		tt := menuWindow(390, 844, &chose)
		if err := open(tt); err != nil {
			t.Fatal(err)
		}
		del, ok := tt.Find("Delete…")
		if !ok {
			t.Fatalf("%s: no menu: %q", name, tt.Texts())
		}
		if !tt.HasText("Open") || !tt.HasText("Rename…") {
			t.Errorf("the sheet lost its groups or items: %q", tt.Texts())
		}
		if del.Y < 844-160 || del.X > 40 {
			t.Errorf("the phone's menu is at %v, not a sheet at the bottom of 844", del)
		}
		// A submenu takes the sheet over, and choosing closes it all.
		if err := tt.Click("Move to"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click("Archive"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		if chose != "archive" || tt.HasText("Rename…") {
			t.Errorf("chose %q, texts %q", chose, tt.Texts())
		}
		chose = ""
	}
}

// On a computer the menu is by its button from its first frame, and the
// keys, the pointer and Escape work it.
func TestMenuOnAComputer(t *testing.T) {
	SetLang("en")
	chose := ""
	tt := menuWindow(1200, 800, &chose)
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	at, ok := tt.Find("Delete…")
	if !ok || at.Y > 300 {
		t.Fatalf("the menu is at %v, not by its ⋯: %q", at, tt.Texts())
	}
	tt.Frame()
	if again, _ := tt.Find("Delete…"); again != at {
		t.Errorf("the menu moved after its first frame: %v, then %v", at, again)
	}
	_ = tt.Click("Not now")
	if chose != "" {
		t.Errorf("a disabled item ran: %q", chose)
	}
	if err := tt.Click("Rename…"); err != nil || chose != "rename" || tt.HasText("Delete…") {
		t.Errorf("%v: chose %q, still shown %v", err, chose, tt.HasText("Delete…"))
	}
	if err := tt.RightClick("A row"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("Delete…") {
		t.Error("Escape left the menu open")
	}
}

// The one floating panel: beside its anchor in the first frame, never past
// the window's edges, its own height or the room it has, and gone when its
// anchor scrolls away.
func TestPopoverFirstFrame(t *testing.T) {
	SetLang("en")
	for _, tc := range []struct {
		name string
		top  float32 // where the anchor is
		rows int
	}{{"below", 40, 3}, {"above", 540, 3}, {"long", 200, 60}} {
		open := ui.NewSignal(false)
		tt := ui.NewTester(func() {
			Scroll().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Box().Style(s.Height(tc.top), s.NoShrink(true))
				b := Btn("Open it", "", BtnDefault, BtnMd).Style(s.Width(100)).OnClick(func() { flip(open) })
				Popover(b, open, PopoverOpts{Title: "Panel"}, func(func()) {
					for range tc.rows {
						ui.Text("a row").Style(s.Height(20), s.NoShrink(true))
					}
				})
				ui.Box().Style(s.Height(1200), s.NoShrink(true))
			})
		}, 800, 600)
		tt.Frame()
		if err := tt.Click("Open it"); err != nil {
			t.Fatal(err)
		}
		box, ok := tt.Find("Panel")
		if !ok {
			t.Fatalf("%s: not open", tc.name)
		}
		tt.Frame()
		tt.Frame()
		if again, _ := tt.Find("Panel"); again != box {
			t.Errorf("%s: it moved after its first frame: %v, then %v", tc.name, box, again)
		}
		if box.Y < popEdge || box.Y+box.H > 600-popEdge+.5 || box.W != 290 {
			t.Errorf("%s: %v is not inside the window", tc.name, box)
		}
		a, _ := tt.Find("Open it")
		if above := box.Y+box.H <= a.Y; above != (tc.name == "above") {
			t.Errorf("%s: panel %v, anchor %v", tc.name, box, a)
		}
		tt.Wheel(ui.Point{X: 700, Y: 300}, 0, 700, true, 0)
		tt.Frame()
		tt.Frame()
		if open.Peek() {
			t.Errorf("%s: it stayed as its anchor scrolled away", tc.name)
		}
	}
}

// Every dialog's buttons are at the right of its foot, Cancel then the one
// that does it (B36), a question's too; what loses something is not done by
// Enter, what does not is.
func TestDialogButtons(t *testing.T) {
	SetLang("en")
	for name, view := range map[string]func(open *ui.Signal[bool], do func()){
		"form": func(open *ui.Signal[bool], do func()) {
			Modal(open, "Rename", 460, func(func()) { Para("Words") }, DialogFoot("Go", BtnPrimary, nil, do))
		},
		"loss": func(open *ui.Signal[bool], do func()) {
			ConfirmDialog(open, Question{Title: "Sure?", Text: "Words", OK: "Go", Do: do})
		},
		"question": func(open *ui.Signal[bool], do func()) {
			ConfirmDialog(open, Question{Text: "Words", OK: "Go", Safe: true, Do: do})
		},
	} {
		done := 0
		tt := ui.NewTesterWith(func() { view(ui.NewSignal(true), func() { done++ }) }, 1000, 700, ui.TesterOptions{})
		for range 6 {
			tt.Frame()
		}
		words, _ := tt.Find("Words")
		cancel, ok1 := tt.AccessByRole(ui.RoleButton, "Cancel")
		do, ok2 := tt.AccessByRole(ui.RoleButton, "Go")
		if !ok1 || !ok2 {
			t.Fatalf("%s: no buttons: %q", name, tt.Texts())
		}
		if gap := do.Bounds.X - cancel.Bounds.X - cancel.Bounds.W; gap != 8 || cancel.Bounds.X < words.X+120 || do.Bounds.Y <= words.Y {
			t.Errorf("%s: Cancel at %v, Go at %v, the words at %v", name, cancel.Bounds, do.Bounds, words)
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if want := map[string]int{"question": 1}[name]; done != want {
			t.Errorf("%s: Enter did it %d times", name, done)
		}
		tt.Close()
	}
}
