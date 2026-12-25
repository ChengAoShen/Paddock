//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// Pictures (zh): the filter in use, each path list open, ⌘K with a scope:
// NUI_SHOTS=dir go test ./nui -run TestConvOrgShots.
func TestConvOrgShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	client.SetLanguage("zh", false)
	nui.SetLang("zh")
	defer func() {
		nui.SetLang("en")
		client.SetLanguage("en", true)
	}()
	for _, width := range []int{1440, 1000} {
		shot := func(tt *ui.Tester, name string) {
			tt.SetScale(2)
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, name+"-"+strconv.Itoa(width)+".png"), tt.Image())
			tt.SetScale(1)
			tt.Frame()
		}
		start := func(path string) (*nui.App, *ui.Tester) {
			b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: path, Sync: true})
			t.Cleanup(func() { a.Close(); b.Close() })
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			tt := tester(t, a.View, width, 900)
			for range 4 {
				tt.Frame()
			}
			return a, tt
		}
		a, tt := start("/session/a-backend")
		shot(tt, "tree-plain")
		a.FilterTree()
		tt.Frame()
		tt.Type("等待")
		tt.Frame()
		shot(tt, "tree-filter")
		w := a.Workspace()
		ag, task, proj := "", "", ""
		for _, x := range w.Agents {
			if x.ID == "a-backend" {
				ag = nui.RoleName(x)
			}
		}
		for _, x := range w.Tasks {
			if x.ID == "t-passkey" {
				task = x.Title
			}
		}
		proj = w.Projects[0].Name
		for i, part := range []string{proj, task, ag} {
			_, tt := start("/session/a-backend")
			if err := tt.Click(nui.T("Show who is around {0}", part)); err != nil {
				t.Logf("%s: %v", part, err)
				continue
			}
			tt.Frame()
			tt.Frame()
			shot(tt, "crumb-"+[]string{"project", "team", "agent"}[i])
		}
		_, tt = start("/board")
		tt.Key(ui.Cmd, ui.KeyK)
		tt.Frame()
		shot(tt, "palette-empty")
		tt.Type("@")
		tt.Frame()
		shot(tt, "palette-at")
		tt.Key(0, ui.KeyBackspace)
		tt.Type("# 研")
		tt.Frame()
		shot(tt, "palette-hash")
	}
}
