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
	palette := func(q string) step {
		return func(t *testing.T, a *nui.App, tt *ui.Tester) {
			a.OpenPalette()
			tt.Frame()
			tt.Type(q)
		}
	}
	fold := func(name string) step {
		return func(t *testing.T, a *nui.App, tt *ui.Tester) {
			for _, x := range tt.AccessAll() {
				if x.Name == name && x.Bounds.X < nui.NavW {
					tt.ClickAt(x.Bounds.X+27, x.Bounds.Y+x.Bounds.H/2) // its twisty
					tt.Move(900, 600)
					return
				}
			}
			t.Logf("no row %q", name)
		}
	}
	for _, s := range []struct {
		name, start string
		h           int
		steps       []step
		crowd       bool
	}{
		{"subagent-click", "/session/a-backend", 900, []step{clickRow("探索代码", 0)}, false},
		{"subagent-cmdclick", "/session/a-backend", 900, []step{clickRow("探索代码", ui.Cmd)}, false},
		{"member-card", "/session/a-lead", 2400, nil, false},
		{"add-hover-plus", "/session/a-lead", 900, []step{hoverRow("安全审查")}, false},
		{"add-row-menu", "/session/a-lead", 900, []step{rightRow("登录页")}, false},
		{"add-sheet-under", "/session/a-lead", 900, []step{addUnder("a-backend")}, false},
		{"palette-empty", "/session/a-lead", 900, []step{palette("")}, false},
		{"palette-subagent", "/session/a-lead", 900, []step{palette("探索")}, false},
		{"palette-project", "/session/a-lead", 900, []step{palette("Research")}, false},
		{"folded-team", "/settings", 900, []step{fold("Web 端通行密钥登录")}, false},
		{"deliverables", "/deliverables", 900, nil, false},
		{"crowd-scrolled", "", 900, nil, true},
	} {
		for _, w := range []int{1440, 1000} {
			if s.crowd {
				t.Setenv("PADDOCK_MOCK_AGENTS", "150")
			}
			client.Language, client.EnglishRoles = "zh", false
			nui.SetLang("zh")
			m := client.NewMock(false)
			start := s.start
			if s.crowd { // a worker far down the tree
				w, _ := m.Workspace(t.Context())
				for _, ag := range w.Agents {
					if ag.ParentID != "" && ag.Role == client.RoleWorker {
						start = "/session/" + ag.ID
					}
				}
			}
			b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
			a := nui.New(b, nui.Options{Start: start, Sync: true})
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
			tt.SetScale(1)
			tt.Key(0, ui.KeyEscape) // a sheet or the palette left open
			tt.Frame()
			a.Close()
			b.Close()
		}
	}
}
