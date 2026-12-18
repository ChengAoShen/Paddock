package settings_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// devStorage is a backend that keeps workspaces and files for itself.
type devStorage struct {
	keepSource
	cleared *bool
}

func (d devStorage) DeviceUse() nui.DeviceUse {
	return nui.DeviceUse{Workspaces: 3 << 20, Hubs: 2, Temp: 5 << 20}
}
func (d devStorage) ClearDeviceCache() { *d.cleared = true }

// The storage page has two cards: the Hub's disk with its limits, and what
// this device keeps, with a button that clears it.
func TestStorageTwoCards(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		nui.SetLang(lang)
		client.SetLanguage(lang, lang == "en")
		nui.SyncReads = true
		b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
		cleared := false
		a := nui.New(devStorage{keepSource{b}, &cleared}, nui.Options{Start: "/settings?section=storage", Sync: true})
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
		tt := ui.NewTester(a.View, 1100, 2600)
		tt.Frame()
		tt.Frame()
		want := []string{"On the Hub", "On this device", "Kept Hub workspaces", "Clear this device's cache", "Purge archived conversations after"}
		if lang == "zh" {
			want = []string{"在 Hub 上", "这台设备上", "保存的 Hub 工作区", "清除这台设备的缓存", "归档的对话保留", "2 个 Hub"}
		}
		for _, s := range want {
			if !tt.HasText(s) {
				t.Fatalf("%s: no %q: %q", lang, s, tt.Texts())
			}
		}
		if dir := os.Getenv("STORAGE_SHOTS"); dir != "" {
			nuitest.SavePNG(t, filepath.Join(dir, "storage-"+lang+".png"), tt.Image())
		}
		clear := "Clear"
		if lang == "zh" {
			clear = "清除"
		}
		if err := tt.Click(clear); err != nil {
			t.Fatal(err)
		}
		if !cleared {
			t.Fatalf("%s: Clear did not reach the backend", lang)
		}
		a.Close()
		b.Close()
		nui.SyncReads = false
	}
	nui.SetLang("en")
}

// "Clean up now" answers: what it freed, or that nothing was over a limit
// (0.0.22 said nothing at all, and seemed to do nothing).
func TestStorageCleanNowSays(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	defer func() { nui.SyncReads = false }()
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	defer b.Close()
	cleared := false
	a := nui.New(devStorage{keepSource{b}, &cleared}, nui.Options{Start: "/settings?section=storage", Sync: true})
	defer a.Close()
	tt := ui.NewTester(a.View, 1100, 1400)
	tt.Frame()
	tt.Frame()
	// the row's title says it too: the button is at the right end of its
	// row, under the limits' menus
	row, ok := tt.Find("About Clean up now")
	menu, ok2 := tt.Find("4 GB")
	if !ok || !ok2 {
		t.Fatal("no Clean up now row")
	}
	tt.ClickAt(menu.X+menu.W-12, row.Y+row.H/2)
	tt.Frame()
	tt.Frame()
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "2-storage-clean-"+os.Getenv("NUI_SHOTS_TAG")+".png"), tt.Image())
	}
	if !tt.HasText("Nothing to clean up: everything is within the limits.") {
		t.Fatalf("no answer after Clean up now: %q", tt.Texts())
	}
	if !tt.HasText("2 GB") {
		t.Errorf("the default log limit is not 2 GB: %q", tt.Texts())
	}
}
