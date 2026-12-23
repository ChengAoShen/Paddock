package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// The sample is read in sync (newApp): two frames show a page, no waiting
// for work off the main thread.
func TestOpenCloseMainPages(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 780, 852)
	frames(tt, 2)
	for _, path := range []string{"/home", "/plan", "/board", "/sessions", "/session/a-backend", "/agents", "/library", "/library/browser", "/devices", "/routing", "/quotas", "/deliverables", "/me", "/onboarding"} {
		t.Run(path, func(t *testing.T) {
			a.Router.Push(path)
			frames(tt, 2)
			if a.Router.Path() != path {
				t.Fatalf("opened %s", a.Router.Path())
			}
			if err := tt.Click(nui.T("Back") + " (⌘[)"); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			if a.Router.Path() != "/settings" {
				t.Fatalf("returned to %s", a.Router.Path())
			}
		})
	}
}

// The pages Settings used to link: on a computer from the sidebar's More
// (open), on a phone from the Me tab; Back returns to where they were
// opened.
func TestOpenCloseSettingsLinks(t *testing.T) {
	for _, screen := range []struct {
		name  string
		width int
		phone bool
	}{{"desktop", 1440, false}, {"phone", 393, true}} {
		t.Run(screen.name, func(t *testing.T) {
			a, _ := newApp(t, "/settings")
			view := a.View
			home := nui.T("Appearance")
			if screen.phone {
				view, home = a.PhoneView("/me"), nui.T("Settings")
			}
			tt := ui.NewTester(view, screen.width, 852)
			// The sidebar shows every entry (no More); on a phone Me has the
			// resources (Rules are on the Plan tab, SPEC §5).
			links := []string{"Devices", "Agent programs"}
			for _, link := range links {
				frames(tt, 2)
				if err := tt.Click(nui.T(link)); err != nil {
					t.Fatal(err)
				}
				frames(tt, 2)
				back := nui.T("Back") + " (⌘[)"
				if screen.phone {
					back = nui.T("Back")
				}
				if err := tt.Click(back); err != nil {
					t.Fatal(err)
				}
				frames(tt, 2)
				if !tt.HasText(home) {
					t.Fatalf("%s: did not return", link)
				}
			}
		})
	}
}

func TestOpenCloseQuotaSheet(t *testing.T) {
	for _, phone := range []bool{false, true} {
		a, _ := newApp(t, "/quotas?add=1")
		view, width := a.View, 780
		if phone {
			view, width = a.PhoneView("/quotas?add=1"), 393
		}
		tt := ui.NewTester(view, width, 852)
		frames(tt, 2)
		if !tt.HasText(nui.T("Add a subscription or API key")) {
			t.Fatalf("phone=%v: missing add sheet", phone)
		}
		if err := tt.Click(nui.T("Close")); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		if tt.HasText(nui.T("Add a subscription or API key")) {
			t.Fatalf("phone=%v: sheet remained open", phone)
		}
		if phone {
			if err := tt.Click(nui.T("Add subscription")); err != nil {
				t.Fatal(err)
			}
		} else {
			a.Router.Push("/quotas?add=1")
		}
		frames(tt, 2)
		if !tt.HasText(nui.T("Add a subscription or API key")) {
			t.Fatalf("phone=%v: sheet did not reopen", phone)
		}
		tt.Key(0, ui.KeyEscape)
		frames(tt, 2)
		if tt.HasText(nui.T("Add a subscription or API key")) {
			t.Fatalf("phone=%v: Escape did not close the sheet", phone)
		}
	}
}

func TestOpenCloseBoardPanels(t *testing.T) {
	t.Run("desktop approvals", func(t *testing.T) {
		a, _ := newApp(t, "/board")
		tt := ui.NewTester(a.View, 780, 852)
		button := nui.T("Approvals and team messages")
		for _, escape := range []bool{false, true} {
			frames(tt, 2)
			if err := tt.Click(button); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			if !tt.HasText(nui.T("Close")) {
				t.Fatal("approval drawer did not open")
			}
			if escape {
				tt.Key(0, ui.KeyEscape)
			} else if err := tt.Click(nui.T("Close")); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			if tt.HasText(nui.T("Close")) {
				t.Fatal("approval drawer remained open")
			}
		}
	})
	t.Run("phone graph deep link", func(t *testing.T) {
		a, _ := newApp(t, "/board")
		tt := ui.NewTester(a.PhoneView("/board?view=graph"), 393, 852)
		frames(tt, 2)
		if err := tt.Click(nui.T("Close")); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		if !tt.HasText(nui.T("Teams")) || !tt.HasText(nui.T("Search the text of every conversation")) {
			t.Fatal("phone graph did not return to the board")
		}
	})
}
