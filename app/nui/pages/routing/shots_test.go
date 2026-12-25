package routing

import (
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The page's states in Chinese, on a computer and a phone: the page, a
// group's path lit, the drawer with 现在试一次, 为什么走这里, and a link's
// numbers under the pointer; pictures with NUI_SHOTS=<dir>.
func TestRoutingShots(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h float32
	}{{"1440", 1440, 1500}, {"1000", 1000, 1700}, {"phone", 402, 2000}} {
		for _, state := range []string{"page", "hover", "node", "drawer", "why"} {
			phone := size.name == "phone"
			if phone && (state == "hover" || state == "node") {
				continue
			}
			t.Run(size.name+"-"+state, func(t *testing.T) {
				a, _ := nuitest.App(t, sample.New(false), "zh", "/routing", nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
				view := a.View
				if phone {
					view = a.PhoneView("/routing")
				}
				tt := nuitest.Window(t, view, size.w, size.h)
				group := nui.T("Open {0}", "coding")
				point := func(what string) {
					r, ok := tt.Find(what)
					if !ok {
						t.Fatalf("no %q", what)
					}
					tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
					nuitest.Settle(tt)
				}
				switch state {
				case "hover":
					point(group)
				case "node":
					point("Claude Max")
					nuitest.Want(t, tt, nui.T("Last decisions"), nui.T("Click to show its details"))
				case "drawer":
					nuitest.Click(t, tt, group, nui.T("See who it would pick now"))
					nuitest.Want(t, tt, nui.T("Try it now"))
				case "why":
					for _, e := range tt.AccessAll() {
						if e.Role == ui.RoleButton && strings.Contains(e.Name, "为什么走 ") {
							tt.ClickAt(ui.Point{X: e.Bounds.X + e.Bounds.W/2, Y: e.Bounds.Y + e.Bounds.H/2})
							break
						}
					}
					nuitest.Settle(tt)
					nuitest.Want(t, tt, nui.T("Why it went here"))
				}
				nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "route-"+state+"-"+size.name)
			})
		}
	}
}

// A read with nothing new makes nothing: the diagram and the log stay.
func TestRoutingKept(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/routing")
	tt := nuitest.Window(t, a.View, 1440, 2000)
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
}

// What the page is for is the tip of its title, right by it.
func TestRoutingTip(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/routing")
	tt := nuitest.Window(t, a.View, 1440, 900)
	for _, x := range tt.AccessAll() {
		if x.Name == "Routing" && x.Bounds.X > 250 {
			nuitest.TipBesideRect(t, tt, x.Bounds, "One name for several models; the right one is picked for you")
			return
		}
	}
	t.Fatal("no title")
}
