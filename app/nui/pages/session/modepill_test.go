package session

import (
	"context"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// With bypass already on, each choice under it in the mode menu shows at
// once: 30 minutes and 2 hours put the minutes left on the pill, and
// Bypass itself takes the limit away again.
func TestBypassChoicesUnderBypass(t *testing.T) {
	a, m := newApp(t, "/session/a-lead", false)
	if err := m.SetMode(t.Context(), "a-lead", "bypass", 0); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	pill := "Bypass"
	choose := func(path ...string) {
		t.Helper()
		if err := tt.Click(pill); err != nil {
			t.Fatalf("no mode pill %q: %v in %q", pill, err, tt.Texts())
		}
		tt.Frame()
		if err := tt.ChooseMenuItem(path...); err != nil {
			t.Fatalf("%v; menu %q", err, tt.Menu())
		}
		tt.Frame()
	}
	choose("Bypass for a while", "30 minutes")
	if !tt.HasText("Bypass · 30 min left") {
		t.Fatalf("30 minutes did not show: %q", tt.Texts())
	}
	pill = "Bypass · 30 min left"
	choose("Bypass for a while", "2 hours")
	if !tt.HasText("Bypass · 120 min left") {
		t.Fatalf("2 hours did not show: %q", tt.Texts())
	}
	pill = "Bypass · 120 min left"
	choose("Bypass")
	if tt.HasText("Bypass · 120 min left") || !tt.HasText("Bypass") {
		t.Fatalf("until revoked did not show: %q", tt.Texts())
	}
}

// slowHub takes a mode without showing it yet (the Hub answered, the
// workspace is not read again), or refuses it when fail is set.
type slowHub struct {
	*client.Mock
	fail bool
	sets *int
}

func (s slowHub) SetMode(ctx context.Context, id, mode string, minutes int) error {
	*s.sets++
	if s.fail {
		return errors.New("refused")
	}
	return nil
}

// Every press shows on the pill at once, before the Hub's change is read;
// a refused one puts the pill back.
func TestModePillShowsChoiceAtOnce(t *testing.T) {
	for _, fail := range []bool{false, true} {
		sets := 0
		a, m := newAppOn(t, func(m *client.Mock) client.Source { return slowHub{m, fail, &sets} }, "/session/a-lead", false)
		if err := m.SetMode(t.Context(), "a-lead", "bypass", 0); err != nil {
			t.Fatal(err)
		}
		pageStateOf(a).pendingModes = map[string]pendingMode{}
		tt := ui.NewTester(a.View, 1440, 900)
		tt.Frame()
		if err := tt.Click("Bypass"); err != nil {
			t.Fatalf("%v in %q", err, tt.Texts())
		}
		tt.Frame()
		if err := tt.ChooseMenuItem("Bypass for a while", "30 minutes"); err != nil {
			t.Fatalf("%v; menu %q", err, tt.Menu())
		}
		tt.Frame()
		if sets != 1 {
			t.Fatalf("SetMode called %d times", sets)
		}
		shown := tt.HasText("Bypass · 30 min left")
		if !fail && !shown {
			t.Fatalf("the press did not show: %q", tt.Texts())
		}
		if fail && shown {
			t.Fatalf("a refused choice still shows")
		}
	}
}
