package nui_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// scrollTo scrolls the page until s is near the top of the window.
func scrollTo(t *testing.T, tt *ui.Tester, s string, w, top float32) {
	t.Helper()
	last := float32(-1)
	for range 40 {
		r, ok := tt.Find(s)
		if ok && r.Y >= 0 && (r.Y <= top+120 || r.Y == last) {
			return // there, or the page's end
		}
		last = r.Y
		tt.Scroll(w/2, 400, 0, 300)
		for range 2 {
			tt.Frame()
		}
	}
	t.Fatalf("%q never came into view: %q", s, tt.Texts())
}

// Settings › Privacy: masking is the Hub's switch (not the app's), and
// sharing shows where it listens, the machines with their use and limits,
// and the pools this machine borrows; nothing on it does nothing.
func TestPrivacySection(t *testing.T) {
	nui.SetLang("en")
	a, b := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 2600)
	for range 3 {
		tt.Frame()
	}
	for _, s := range []string{"Mask secrets", "Share subscriptions on the local network", "Listening on 192.168.1.20:3539",
		"MacBook Air", "Studio PC", "Use another machine's pool", "From Office Mac mini",
		"Sharing a subscription beyond its owner may be against the provider's terms."} {
		if !tt.HasText(s) {
			t.Errorf("no %q: %q", s, tt.Texts())
		}
	}
	sw, ok := tt.AccessByRole(ui.RoleSwitch, "Mask secrets")
	if !ok {
		t.Fatal("no mask switch")
	}
	tt.ClickAt(sw.Bounds.X+sw.Bounds.W/2, sw.Bounds.Y+sw.Bounds.H/2)
	for range 4 {
		tt.Frame()
	}
	w, _ := b.Source().Workspace(t.Context())
	if w.Mask == nil || *w.Mask {
		t.Fatalf("the switch did not turn the Hub's masking off: %v", w.Mask)
	}
	if err := tt.Click("Show a code"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	if !tt.HasText("Copy") {
		t.Errorf("no code shown: %q", tt.Texts())
	}
}

// PRIV_SHOTS=<dir>: pictures of the section (zh, desktop 1440 and 1000,
// and the phone), with a code shown, and a conversation's "N masked".
func TestPrivacyShots(t *testing.T) {
	dir := os.Getenv("PRIV_SHOTS")
	if dir == "" {
		t.Skip("PRIV_SHOTS not set")
	}
	for _, v := range []struct {
		name  string
		w, h  int
		phone bool
	}{{"settings-privacy-zh-1440", 1440, 900, false}, {"settings-privacy-zh-1000", 1000, 800, false}, {"settings-privacy-zh-phone", 390, 844, true}} {
		t.Run(v.name, func(t *testing.T) {
			var a *nui.App
			if v.phone {
				b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
				t.Cleanup(func() { b.Close() })
				a = nui.New(b, nui.Options{Start: "/settings", Sync: true})
				t.Cleanup(a.Close)
			} else {
				a, _ = newApp(t, "/settings")
			}
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			tt := ui.NewTesterWith(a.View, v.w, v.h, ui.TesterOptions{})
			tt.SetScale(2)
			for range 4 {
				tt.Frame()
			}
			scrollTo(t, tt, "隐私", float32(v.w), 60)
			shot(t, tt, filepath.Join(dir, v.name+".png"))
			if err := tt.Click("显示代码"); err != nil {
				t.Fatal(err)
			}
			for range 4 {
				tt.Frame()
			}
			scrollTo(t, tt, "使用另一台机器的额度池", float32(v.w), float32(v.h)/2)
			shot(t, tt, filepath.Join(dir, v.name+"-peers.png"))
		})
	}
	t.Run("session-masked-zh-1440", func(t *testing.T) {
		a, _ := newApp(t, "/session/a-backend")
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
		tt.SetScale(2)
		for range 4 {
			tt.Frame()
		}
		if !tt.HasText("已遮盖 2 处") {
			t.Errorf("no masked note: %q", tt.Texts())
		}
		shot(t, tt, filepath.Join(dir, "session-masked-zh-1440.png"))
	})
}
