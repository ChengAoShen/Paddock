package nui_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Pictures, in Chinese at 1440 and 1000, of the sidebar's tree and what
// it opens: NUI_SHOTS=dir go test ./nui -run TestTreeShots.
func TestTreeShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	defer func() {
		nui.SetLang("en")
		client.Language, client.EnglishRoles = "en", true
	}()
	type step func(t *testing.T, a *nui.App, tt *ui.Tester)
	clickRow := func(name string, mods ui.Modifiers) step {
		return func(t *testing.T, a *nui.App, tt *ui.Tester) {
			for _, x := range tt.AccessAll() {
				if x.Name == name && x.Bounds.X < nui.NavW {
					tt.ClickAtWith(mods, x.Bounds.X+x.Bounds.W/2, x.Bounds.Y+x.Bounds.H/2)
					return
				}
			}
			t.Logf("no row %q (the sidebar is a rail at this width)", name)
		}
	}
	hoverRow := func(name string) step {
		return func(t *testing.T, a *nui.App, tt *ui.Tester) {
			for _, x := range tt.AccessAll() {
				if x.Name == name && x.Bounds.X < nui.NavW {
					tt.Move(x.Bounds.X+x.Bounds.W/2, x.Bounds.Y+x.Bounds.H/2)
					return
				}
			}
			t.Logf("no row %q", name)
		}
	}
	rightRow := func(name string) step {
		return func(t *testing.T, a *nui.App, tt *ui.Tester) {
			for _, x := range tt.AccessAll() {
				if x.Name == name && x.Bounds.X < nui.NavW {
					tt.RightClickAt(x.Bounds.X+x.Bounds.W/2, x.Bounds.Y+x.Bounds.H/2)
					return
				}
			}
			t.Logf("no row %q", name)
		}
	}
	addUnder := func(id string) step {
		return func(t *testing.T, a *nui.App, tt *ui.Tester) { nui.AddAgentUnder(a, id) }
	}
	for _, s := range []struct {
		name, start string
		h           int
		steps       []step
	}{
		{"subagent-click", "/session/a-backend", 900, []step{clickRow("探索代码", 0)}},
		{"subagent-cmdclick", "/session/a-backend", 900, []step{clickRow("探索代码", ui.Cmd)}},
		{"member-card", "/session/a-lead", 2400, nil},
		{"add-hover-plus", "/session/a-lead", 900, []step{hoverRow("安全审查")}},
		{"add-row-menu", "/session/a-lead", 900, []step{rightRow("登录页")}},
		{"add-sheet-under", "/session/a-lead", 900, []step{addUnder("a-backend")}},
	} {
		for _, w := range []int{1440, 1000} {
			client.Language, client.EnglishRoles = "zh", false
			nui.SetLang("zh")
			b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: s.start, Sync: true})
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			tt := ui.NewTester(a.View, w, s.h)
			for range 4 {
				tt.Frame()
			}
			for _, st := range s.steps {
				st(t, a, tt)
				for range 10 {
					tt.Frame()
				}
			}
			tt.SetScale(2)
			tt.Frame()
			shot(t, tt, filepath.Join(dir, s.name+"-zh-"+strconv.Itoa(w)+".png"))
			a.Close()
			b.Close()
		}
	}
}
