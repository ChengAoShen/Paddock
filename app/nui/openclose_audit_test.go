package nui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

func TestOpenCloseMainPages(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 780, 852)
	settle(tt)
	for _, path := range []string{"/home", "/plan", "/board", "/sessions", "/session/a-backend", "/agents", "/library", "/browser", "/devices", "/routing", "/quotas", "/deliverables", "/new", "/me", "/onboarding"} {
		t.Run(path, func(t *testing.T) {
			a.Router.Push(path)
			settle(tt)
			if a.Router.Path() != path {
				t.Fatalf("opened %s", a.Router.Path())
			}
			if err := tt.Click(nui.T("Back") + " (⌘[)"); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if a.Router.Path() != "/settings" {
				t.Fatalf("returned to %s", a.Router.Path())
			}
		})
	}
}

// The old addresses of the plan lead to it in place of themselves: Back
// from there returns to where they were opened, not to the old address.
func TestOldPlanAddressesRedirect(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	settle(tt)
	for from, to := range map[string]string{
		"/schedule":               "/plan",
		"/rules":                  "/plan?tab=rules",
		"/schedule?event=ev-none": "/plan?event=ev-none",
	} {
		a.Router.Push(from)
		settle(tt)
		if got := a.Router.Location(); got != to {
			t.Fatalf("%s led to %s, want %s", from, got, to)
		}
		if err := tt.Click(nui.T("Back") + " (⌘[)"); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if got := a.Router.Path(); got != "/settings" {
			t.Fatalf("Back from %s went to %s", from, got)
		}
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
			// The sidebar shows every entry (no More); Rules are no entry
			// there, only on the phone's Me.
			links := []string{"Devices", "Agent programs"}
			if screen.phone {
				links = append([]string{"Rules"}, links...)
			}
			for _, link := range links {
				settle(tt)
				if err := tt.Click(nui.T(link)); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				back := nui.T("Back") + " (⌘[)"
				if screen.phone {
					back = nui.T("Back")
				}
				if err := tt.Click(back); err != nil {
					t.Fatal(err)
				}
				settle(tt)
				if !tt.HasText(home) {
					t.Fatalf("%s: did not return", link)
				}
			}
		})
	}
}

func TestOpenCloseQuotaSheet(t *testing.T) {
	for _, phone := range []bool{false, true} {
		a, _ := newApp(t, "/routing?add=1")
		view, width := a.View, 780
		if phone {
			view, width = a.PhoneView("/routing?add=1"), 393
		}
		tt := ui.NewTester(view, width, 852)
		settle(tt)
		if !tt.HasText(nui.T("Add a subscription or API key")) {
			t.Fatalf("phone=%v: missing add sheet", phone)
		}
		if err := tt.Click(nui.T("Close")); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if tt.HasText(nui.T("Add a subscription or API key")) {
			t.Fatalf("phone=%v: sheet remained open", phone)
		}
		if phone {
			if err := tt.Click(nui.T("Add subscription")); err != nil {
				t.Fatal(err)
			}
		} else {
			a.Router.Push("/routing?add=1")
		}
		settle(tt)
		if !tt.HasText(nui.T("Add a subscription or API key")) {
			t.Fatalf("phone=%v: sheet did not reopen", phone)
		}
		tt.Key(0, ui.KeyEscape)
		settle(tt)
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
			settle(tt)
			if err := tt.Click(button); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if !tt.HasText(nui.T("Close")) {
				t.Fatal("approval drawer did not open")
			}
			if escape {
				tt.Key(0, ui.KeyEscape)
			} else if err := tt.Click(nui.T("Close")); err != nil {
				t.Fatal(err)
			}
			settle(tt)
			if tt.HasText(nui.T("Close")) {
				t.Fatal("approval drawer remained open")
			}
		}
	})
	t.Run("phone graph deep link", func(t *testing.T) {
		a, _ := newApp(t, "/board")
		tt := ui.NewTester(a.PhoneView("/board?view=graph"), 393, 852)
		settle(tt)
		if err := tt.Click(nui.T("Close")); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if !tt.HasText(nui.T("Show the graph")) {
			t.Fatal("phone graph did not return to the board")
		}
	})
}
