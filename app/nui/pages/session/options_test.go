package session

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

func option(t *testing.T, d *client.SessionDetail, id string) client.ConfigOption {
	t.Helper()
	for _, o := range d.Options {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("no option %q in %+v", id, d.Options)
	return client.ConfigOption{}
}

// The composer shows the agent's effort as a pill and its other settings
// behind "Agent options": a select as a submenu, a boolean as a toggle.
func TestEffortPillAndOptionsMenu(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	d := detail(t, m, "a-backend")
	eff, ok := client.EffortOption(d.Options)
	if !ok {
		t.Fatalf("the sample session reports no effort: %+v", d.Options)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Effort: " + eff.Label()); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	tt.Frame()
	menu := strings.Join(tt.Menu(), "|")
	for _, ch := range eff.Choices {
		if !strings.Contains(menu, ch.Name) {
			t.Errorf("effort menu has no %q: %q", ch.Name, menu)
		}
	}
	if err := tt.ChooseMenuItem("High"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if got := option(t, detail(t, m, "a-backend"), eff.ID).Value; got != "high" {
		t.Fatalf("effort = %q", got)
	}
	if _, ok := tt.Find("Effort: High"); !ok {
		t.Errorf("the pill does not show the new effort: %q", tt.Texts())
	}

	if err := tt.Click("Agent options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu = strings.Join(tt.Menu(), "|")
	if !strings.Contains(menu, "Collaboration mode") || !strings.Contains(menu, "Fast mode") || strings.Contains(menu, "Reasoning effort") {
		t.Fatalf("options menu: %q", menu)
	}
	if err := tt.ChooseMenuItem("Collaboration mode", "Plan"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if err := tt.Click("Agent options"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Fast mode"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	d = detail(t, m, "a-backend")
	if option(t, d, "collaboration_mode").Value != "plan" || !option(t, d, "fast-mode").On {
		t.Fatalf("after the menu: %+v", d.Options)
	}
}

// An agent that reports no settings gets no pill and no menu.
func TestNoOptionsNoPill(t *testing.T) {
	a, m := newApp(t, "/session/a-explore", false)
	if d := detail(t, m, "a-explore"); len(d.Options) != 0 {
		t.Skipf("the sample session has options: %+v", d.Options)
	}
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if _, ok := tt.Find("Agent options"); ok {
		t.Error("an options menu with nothing in it")
	}
}
