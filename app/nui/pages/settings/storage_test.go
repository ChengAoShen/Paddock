package settings_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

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
	for lang, want := range map[string][]string{
		"en": {"Clear", "On the Hub", "On this device", "Kept Hub workspaces", "Clear this device's cache", "Purge archived conversations after"},
		"zh": {"清除", "在 Hub 上", "这台设备上", "保存的 Hub 工作区", "清除这台设备的缓存", "归档的对话保留", "2 个 Hub"},
	} {
		tt, cleared := storageOn(t, lang, 2600)
		nuitest.Want(t, tt, want...)
		nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "settings-storage-"+lang)
		nuitest.Click(t, tt, want[0])
		if !*cleared {
			t.Fatalf("%s: Clear did not reach the backend", lang)
		}
	}
}

func storageOn(t *testing.T, lang string, h float32) (*ui.Tester, *bool) {
	t.Helper()
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	cleared := new(bool)
	_, tt := settingsWith(t, devStorage{keepSource{b}, cleared}, "/settings?section=storage", lang, 1100, h)
	return tt, cleared
}

// "Clean up now" answers: what it freed, or that nothing was over a limit
// (0.0.22 said nothing at all, and seemed to do nothing).
func TestStorageCleanNowSays(t *testing.T) {
	tt, _ := storageOn(t, "en", 1400)
	// the row's title says it too: the button is at the right end of its
	// row, under the limits' menus
	row, ok := tt.Find("About Free up space")
	menu, ok2 := tt.Find("4 GB")
	if !ok || !ok2 {
		t.Fatal("no Clean up now row")
	}
	tt.ClickAt(ui.Point{X: menu.X + menu.W - 12, Y: row.Y + row.H/2})
	nuitest.Settle(tt)
	if !tt.HasText("Nothing to clean up: everything is within the limits.") {
		t.Fatalf("no answer after Clean up now: %q", tt.Texts())
	}
	if !tt.HasText("2 GB") {
		t.Errorf("the default log limit is not 2 GB: %q", tt.Texts())
	}
}
