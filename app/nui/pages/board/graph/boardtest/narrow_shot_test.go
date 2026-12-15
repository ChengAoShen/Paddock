package boardtest

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/graph"
)

// cardAt is the middle of the agent card named name, in the window.
func cardAt(a *nui.App, t *testing.T, name string) (x, y float32) {
	t.Helper()
	d := graph.Debug(a)
	for _, n := range d.Nodes {
		if n.Agent != nil && graph.CardName(*n.Agent) == name && d.Built[n.ID] {
			return d.Root.X + d.TX + (n.X+n.W/2)*d.K, d.Root.Y + d.TY + (n.Y+n.H/2)*d.K
		}
	}
	t.Fatalf("no card %q in view", name)
	return 0, 0
}

// Pictures of a Graph area too narrow for the docked panel (the site's
// demo, a small window: 1280 × 800 with the sidebar and the right
// column): the first view with a team open, a click's floating card, a
// click on another card, Escape, the hover card. Light and dark, in
// Chinese: NUI_SHOTS=dir go test ./nui/pages/board/graph/boardtest -run TestGraphNarrowShots.
func TestGraphNarrowShots(t *testing.T) {
	if os.Getenv("NUI_SHOTS") == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, dark := range []bool{false, true} {
		look := map[bool]string{false: "light", true: "dark"}[dark]
		t.Run(look, func(t *testing.T) {
			client.SetLanguage("zh", false)
			nui.SetLang("zh")
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: "/board", Sync: true})
			t.Cleanup(func() {
				a.Close()
				b.Close()
				nui.SetLang("en")
				client.SetLanguage("en", true)
			})
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			tt := ui.NewTesterWith(a.View, 1280, 800, ui.TesterOptions{Dark: dark})
			steps(tt, 40)
			if d := graph.Debug(a); d.Root.W >= 780 {
				t.Fatalf("graph area %v wide: not narrow", d.Root.W)
			}
			name := func(s string) string { return fmt.Sprintf("narrow-%s-%s", look, s) }
			shot(t, tt, name("1-first"))
			tt.ClickAt(cardAt(a, t, "登录页"))
			steps(tt, 6)
			if graph.Debug(a).Pop.W == 0 {
				t.Error("no floating card after a click")
			}
			shot(t, tt, name("2-click-login"))
			tt.ClickAt(cardAt(a, t, "安全审查"))
			steps(tt, 6)
			shot(t, tt, name("3-click-another"))
			tt.Key(0, ui.KeyEscape)
			steps(tt, 4)
			if graph.Debug(a).Pop.W != 0 {
				t.Error("floating card still there after Escape")
			}
			shot(t, tt, name("4-escape"))
			tt.Move(cardAt(a, t, "安全审查"))
			tt.Advance(700 * time.Millisecond)
			steps(tt, 4)
			shot(t, tt, name("5-hover"))
		})
	}
}
