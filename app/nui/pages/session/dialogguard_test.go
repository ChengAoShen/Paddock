package session

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui/pages/addagent"
)

// A phone's Add an agent sheet with text typed in it stays open on a tap
// on the scrim; Cancel closes it. With nothing typed the tap closes it.
func TestPhoneAddAgentSheetKeepsTypedText(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", true)
	tt := ui.NewTester(a.PhoneView("/session/a-lead"), 402, 874)
	open := func() {
		tt.Frame()
		if err := tt.Click("More"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.ChooseMenuItem("Add an agent…"); err != nil {
			t.Fatalf("%v; menu %q", err, tt.Menu())
		}
		tt.Frame()
		tt.Frame()
		if !addagent.Shown(a) {
			t.Fatalf("no sheet: %q", tt.Texts())
		}
	}
	open()
	tt.ClickAt(200, 20) // the scrim above the sheet
	tt.Frame()
	if addagent.Shown(a) {
		t.Fatal("a tap on the scrim did not close an empty sheet")
	}
	open()
	if err := tt.Click("What to change, where, and how to know it is done"); err != nil {
		t.Fatal(err)
	}
	tt.Type("fix the flaky test")
	tt.Frame()
	tt.ClickAt(200, 20)
	tt.Frame()
	if !addagent.Shown(a) {
		t.Fatal("a tap on the scrim closed a sheet with typed text")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if addagent.Shown(a) {
		t.Fatal("Cancel did not close it")
	}
}

// The advisor's question dialog keeps what was typed against a click
// outside, and Escape closes it.
func TestAdvisorQuestionKeepsTypedText(t *testing.T) {
	a, _ := newApp(t, "/session/a-retry", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("More"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Ask the advisor…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Type("Is the mutex needed?")
	tt.Frame()
	tt.ClickAt(5, 500)
	tt.Frame()
	if !tt.HasText("It reads this conversation's work and answers here.") {
		t.Fatalf("a click outside closed the dialog with a question typed: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if tt.HasText("It reads this conversation's work and answers here.") {
		t.Fatalf("Escape did not close it: %q", tt.Texts())
	}
}
