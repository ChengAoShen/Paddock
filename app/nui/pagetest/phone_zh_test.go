//go:build !js

package pagetest

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// In Chinese every phone screen shows Chinese for the words the app
// says: no text on it is an English key the tables translate. The tabs'
// names and the Me rows included.
func TestPhoneScreensChineseNoEnglishLeft(t *testing.T) {
	client.SetLanguage("zh", false)
	t.Cleanup(func() { client.SetLanguage("en", true); nui.SetLang("en") })
	brand := map[string]bool{"Paddock": true, "Hub": true, "Team": true, "Agent": true}
	paths := []string{"/home", "/board", "/plan", "/me"}
	work, res, end := nui.PhoneMeRows()
	for _, id := range append(append(work, res...), end...) {
		paths = append(paths, nui.NavPageOf(id).Path)
	}
	for _, path := range paths {
		b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: path, Sync: true})
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.PhoneView(path), 390, 844)
		for range 3 {
			tt.Frame()
		}
		for _, s := range tt.Texts() {
			// Names kept in English: the brand, the Hub, and data (agent
			// and worker names the sample gives).
			if brand[s] || strings.HasPrefix(s, "Worker ") {
				continue
			}
			if nui.HasZh(s) {
				t.Errorf("%s: %q is English on the phone in Chinese", path, s)
			}
		}
		a.Close()
		b.Close()
	}
	// The tab bar's names.
	for _, id := range nui.PhoneTabs {
		n := nui.NavPageOf(id)
		if got := n.Title(true); nui.HasZh(n.Label) && got == n.Label {
			t.Errorf("tab %s is %q in Chinese", id, got)
		}
	}
}

// The tab bar's names follow the language when it changes after start
// (the Settings page's choice): the App tells the shell.
func TestLanguageChangeIsTold(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	defer a.Close()
	var got []string
	a.OnLanguage(func(l string) { got = append(got, l) })
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	a.SaveSettings(func(s *nui.Settings) { s.Language = "en" })
	t.Cleanup(func() { nui.SetLang("en") })
	if len(got) != 2 || got[0] != "zh" || got[1] != "en" {
		t.Errorf("told %v, want [zh en]", got)
	}
}
