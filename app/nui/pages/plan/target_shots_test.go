package plan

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

// PLAN_SHOTS=dir: the new-plan drawer going to an agent that is there
// (the board's 加入计划…), at 1440, 1000 and a phone's 393.
func TestTargetShots(t *testing.T) {
	dir := os.Getenv("PLAN_SHOTS")
	if dir == "" {
		t.Skip("PLAN_SHOTS not set")
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
		event bool
	}{{"drawer-1440", 1440, 1100, false, false}, {"drawer-1000", 1000, 1200, false, false}, {"drawer-event-1440", 1440, 1100, false, true}, {"drawer-phone", 393, 1500, true, false}} {
		t.Run(s.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			nui.SetLang("zh")
			t.Cleanup(func() { nui.SetLang("en") })
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })
			m := sample.New(false)
			b := nui.NewSourceBackend(m, nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			path := "/plan?new=1&target=a-backend"
			a := nui.New(b, nui.Options{Start: path, Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			view := a.View
			if s.phone {
				view = a.PhoneView(path)
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			frames(tt, 4)
			if d := pageStateOf(a).lastDrawer; d != nil {
				d.rule.r.What.Text = "每天早上看一眼 CI，失败就修"
				if s.event {
					d.at = timeDeadline
					d.ev.event.Title = "周五前交登录页"
				}
			}
			frames(tt, 3)
			nuitest.SavePNG(t, filepath.Join(dir, "plan-"+s.name+".png"), tt.Image())
		})
	}
}
