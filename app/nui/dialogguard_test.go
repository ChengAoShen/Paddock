package nui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func guardTester(open *bool, opts ...DialogOpt) *ui.Tester {
	SetLang("en")
	guard.away, guard.since = false, time.Time{}
	return ui.NewTester(func(c *ui.Context) {
		ui.Text(c, "Page")
		SheetDialog(c, open, "Add", 400, func() { ui.Text(c, "Body") }, nil, opts...)
	}, 800, 600)
}

func TestOutsideClickClosesPlainDialog(t *testing.T) {
	open := true
	tt := guardTester(&open)
	tt.Frame()
	tt.Frame()
	tt.ClickAt(5, 5)
	tt.Frame()
	if open {
		t.Fatal("a click outside did not close an idle dialog")
	}
}

func TestActivatingClickKeepsDialog(t *testing.T) {
	open := true
	tt := guardTester(&open)
	tt.Frame()
	tt.SetWindowActive(false)
	tt.Frame()
	tt.SetWindowActive(true)
	tt.ClickAt(5, 5)
	tt.Frame()
	if !open {
		t.Fatal("the click that activated the window closed the dialog")
	}
	tt.Advance(activationGrace + 100*time.Millisecond)
	tt.Frame()
	tt.ClickAt(5, 5)
	tt.Frame()
	if open {
		t.Fatal("a later click outside did not close the dialog")
	}
}

func TestBusyDialogIgnoresOutsideClick(t *testing.T) {
	open := true
	tt := guardTester(&open, Busy(true))
	tt.Frame()
	tt.Frame()
	tt.ClickAt(5, 5)
	tt.Frame()
	if !open {
		t.Fatal("a click outside closed a busy dialog")
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if open {
		t.Fatal("the Close button did not close a busy dialog")
	}
}

func TestBusyDialogEscape(t *testing.T) {
	open, asked := true, 0
	tt := guardTester(&open, Busy(true), EscapeAsks(func() { asked++ }))
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !open || asked == 0 {
		t.Fatalf("Escape on a busy dialog: open=%v asked=%d", open, asked)
	}
	open = true
	tt2 := guardTester(&open, Busy(true))
	tt2.Frame()
	tt2.Key(0, ui.KeyEscape)
	tt2.Frame()
	if open {
		t.Fatal("Escape did not close a busy dialog that asks nothing")
	}
}
