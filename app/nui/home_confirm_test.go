package nui_test

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func TestHomeBotProposalConfirmationCard(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	m := sample.New(false)
	m.SetSecretary(true) // the line to the Bot shows only while it is on
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTester(a.View, 1440, 1000)
	tt.Frame()

	beforeEvents, err := m.Deadlines(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	beforeRules, err := m.AutoRules(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// 1. Type a natural-language event → confirmation card pops up, does NOT auto-create yet.
	if err := tt.Click("Say something, or assign a task…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("tomorrow 14:00 ship slides")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Confirm before creating") || !tt.HasText("Scheduled event") {
		t.Fatalf("expected event confirmation card, got %q", tt.Texts())
	}
	// Escape dismisses without creating.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("Confirm before creating") {
		t.Fatal("Escape did not dismiss confirmation card")
	}
	midEvents, _ := m.Deadlines(context.Background(), "")
	if len(midEvents) != len(beforeEvents) {
		t.Fatalf("event created before confirm: %d vs %d", len(midEvents), len(beforeEvents))
	}

	// 2. Submit again and Confirm & create → event is created.
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Confirm & create"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	afterEvents, _ := m.Deadlines(context.Background(), "")
	if len(afterEvents) != len(beforeEvents)+1 {
		t.Fatalf("expected 1 new event, got %d vs %d", len(afterEvents), len(beforeEvents))
	}

	// 3. Type a recurring rule → Confirm & create → automatic rule is created.
	if err := tt.Click("Say something, or assign a task…"); err != nil {
		t.Fatal(err)
	}
	tt.Type("every day at 09:00 check CI status")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Automatic rule") || !tt.HasText("Confirm & create") {
		t.Fatalf("expected rule confirmation card, got %q", tt.Texts())
	}
	if err := tt.Click("Confirm & create"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	afterRules, _ := m.AutoRules(context.Background())
	if len(afterRules) != len(beforeRules)+1 {
		t.Fatalf("expected 1 new auto rule, got %d vs %d", len(afterRules), len(beforeRules))
	}
}
