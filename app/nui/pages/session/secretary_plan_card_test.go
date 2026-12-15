package session

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
)

// The Secretary Bot's proposed plan waits as a card in its chat; 取消
// drops it and writes nothing.
func TestSecretaryPlanCard(t *testing.T) {
	a, m := newApp(t, "/session/"+sample.MockSecretaryID, false)
	m.SetSecretary(true)
	tt := ui.NewTester(a.View, 1440, 1000)
	frames(tt, 4)
	for _, s := range []string{"Proposed plan", "Morning CI check", "Backend", "Confirm", "Cancel"} {
		if !tt.HasText(s) {
			txt := tt.Texts()
			t.Fatalf("no %q on the card: %q", s, txt[max(0, len(txt)-25):])
		}
	}
	before, _ := m.Deadlines(context.Background(), "")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 4)
	if tt.HasText("Morning CI check") {
		t.Fatal("the card stayed after Cancel")
	}
	if after, _ := m.Deadlines(context.Background(), ""); len(after) != len(before) {
		t.Fatal("Cancel wrote a plan")
	}
}

// The card says a repeat in words with its zone and next run, not cron.
func TestSecretaryPlanCardWhenInWords(t *testing.T) {
	a, m := newApp(t, "/session/"+sample.MockSecretaryID, false)
	m.SetSecretary(true)
	tt := ui.NewTester(a.View, 1440, 1000)
	frames(tt, 4)
	found := false
	for _, s := range tt.Texts() {
		if strings.Contains(s, "0 9 * * *") {
			t.Fatalf("raw cron on the card: %q", s)
		}
		if strings.HasPrefix(s, "Every day at 09:00") && strings.Contains(s, "Next ") && strings.Count(s, "Shanghai time") == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no time in words: %q", tt.Texts())
	}
}
