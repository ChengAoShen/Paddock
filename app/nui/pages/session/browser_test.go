package session

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// A conversation that may use the browser has "Use the browser" in its ⋯
// menu; chosen, its header says "Browser" beside the state and the line
// is checked and off.
func TestBrowserItem(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	if strings.Contains(strings.Join(tt.Texts(), "\n"), nui.T("The browser's tools are added to this conversation")) {
		t.Fatal("the browser shows as added before it is")
	}
	if err := tt.Click(nui.T("More")); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !strings.Contains(strings.Join(tt.Menu(), "\n"), "Use the browser") {
		t.Fatalf("menu: %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("Use the browser"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 8)
	found := false
	for _, x := range tt.AccessAll() {
		found = found || x.Name == nui.T("Browser")
	}
	if !found {
		t.Fatalf("no Browser pill: %q", tt.Texts())
	}
}

// Pictures in Chinese for a look (NUI_SHOTS=dir): a conversation with the
// browser on at 1440, 1000 and 520 wide; the ⋯ menu's lines of one where
// it is not on yet go to browser-menu.txt.
func TestBrowserShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	nui.SetLang("zh")
	client.SetLanguage("zh", false)
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	for _, w := range []int{1440, 1000, 520} {
		a, _ := newApp(t, "/session/a-frontend", false)
		a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
		tt := ui.NewTester(a.View, w, 900)
		tt.SetScale(2)
		frames(tt, 8)
		nuitest.SavePNG(t, filepath.Join(dir, "browser-on-"+strconv.Itoa(w)+".png"), tt.Image())
	}
	a, _ := newApp(t, "/session/a-lead", false)
	a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	if err := tt.Click(nui.T("More")); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := os.WriteFile(filepath.Join(dir, "browser-menu.txt"), []byte(strings.Join(tt.Menu(), "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}
