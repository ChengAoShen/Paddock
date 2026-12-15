package routing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// TestU5Shots renders the routing page's states (ROUTING_SHOTS=<dir>),
// zh at 1440, 1000 and the phone: the page, a group's path lit, the
// drawer with 现在试一次, and 为什么走这里.
func TestU5Shots(t *testing.T) {
	dir := os.Getenv("ROUTING_SHOTS")
	if dir == "" {
		t.Skip("ROUTING_SHOTS not set")
	}
	frames := func(tt *ui.Tester) {
		for range 4 {
			tt.Frame()
		}
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
	}{{"1440", 1440, 1500, false}, {"1000", 1000, 1700, false}, {"phone", 393, 2000, true}} {
		for _, state := range []string{"page", "hover", "drawer", "why"} {
			if s.phone && state == "hover" {
				continue
			}
			t.Run(s.name+"-"+state, func(t *testing.T) {
				client.SetLanguage("zh", false)
				nui.SyncReads = true
				t.Cleanup(func() { nui.SyncReads = false })
				b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
				t.Cleanup(func() { b.Close() })
				a := nui.New(b, nui.Options{Start: "/routing", Sync: true})
				t.Cleanup(a.Close)
				a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
				view := a.View
				if s.phone {
					view = a.PhoneView("/routing")
				}
				tt := ui.NewTester(view, s.w, s.h)
				tt.SetScale(2)
				frames(tt)
				group := nui.T("Open {0}", "group/coding")
				switch state {
				case "hover":
					r, ok := tt.Find(group)
					if !ok {
						t.Fatalf("no %q", group)
					}
					tt.Move(r.X+r.W/2, r.Y+r.H/2)
					frames(tt)
				case "drawer":
					if err := tt.Click(group); err != nil {
						t.Fatal(err)
					}
					frames(tt)
					if err := tt.Click(nui.T("See who it would pick now")); err != nil {
						t.Fatal(err)
					}
					frames(tt)
					if !tt.HasText(nui.T("Try it now")) {
						t.Fatal("no try")
					}
				case "why":
					var row ui.AccessInfo
					for _, e := range tt.AccessAll() {
						if e.Role == ui.RoleButton && strings.Contains(e.Name, "为什么走 ") {
							row = e
							break
						}
					}
					if row.Name == "" {
						t.Fatal("no log row")
					}
					tt.ClickAt(row.Bounds.X+row.Bounds.W/2, row.Bounds.Y+row.Bounds.H/2)
					frames(tt)
					if !tt.HasText(nui.T("Why it went here")) {
						t.Fatal("no why popover")
					}
				}
				nuitest.SavePNG(t, filepath.Join(dir, "route-"+state+"-"+s.name+".png"), tt.Image())
			})
		}
	}
}
