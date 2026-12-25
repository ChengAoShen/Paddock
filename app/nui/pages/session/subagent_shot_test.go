package session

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

// Pictures for a look (NUI_SHOTS=dir): a sub-agent's own conversation
// opened beside its parent on a 1440 desktop, and on a phone: its card in
// the parent's conversation with the way to it, then its page.
func TestSubagentConversationShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, lang := range []string{"en", "zh"} {
		app := func(start string, phone bool) *nui.App {
			nui.SetLang(lang)
			client.SetLanguage(lang, lang != "zh")
			t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
			nui.SyncReads = true
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test", Phone: phone})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: start, Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			return a
		}
		a := app("/session/a-lead", false)
		tt := window(t, a.View, 1440, 900)
		tt.SetScale(2)
		frames(tt, 3)
		nui.OpenAgentID(a, "a-explore", false)
		frames(tt, 8)
		nuitest.SavePNG(t, filepath.Join(dir, "subagent-desktop-1440-"+lang+".png"), tt.Image())

		p := app("/session/a-lead", true)
		pt := window(t, p.PhoneView("/session/a-lead"), 402, 874)
		pt.SetScale(2)
		frames(pt, 3)
		card := nui.T("Sub-agent") + " · Explore"
		for i := 0; i < 30; i++ {
			if _, ok := pt.Find(card); ok {
				break
			}
			pt.Scroll(ui.Point{X: 201, Y: 400}, 0, -400)
			frames(pt, 2)
		}
		if err := pt.Click(card); err != nil {
			t.Fatalf("%v in %q", err, pt.Texts())
		}
		frames(pt, 3)
		if r, ok := pt.Find(card); ok {
			pt.Scroll(ui.Point{X: 201, Y: 400}, 0, r.Y-140)
			frames(pt, 3)
		}
		nuitest.SavePNG(t, filepath.Join(dir, "subagent-phone-card-"+lang+".png"), pt.Image())
		if err := pt.Click(nui.T("Open its own conversation")); err != nil {
			t.Fatalf("%v in %q", err, pt.Texts())
		}
		frames(pt, 8)
		if all := strings.Join(pt.Texts(), "\n"); !strings.Contains(all, "read-only") && !strings.Contains(all, "只读") {
			t.Fatalf("the phone did not open its conversation: %q", pt.Texts())
		}
		nuitest.SavePNG(t, filepath.Join(dir, "subagent-phone-"+lang+".png"), pt.Image())
	}
}
