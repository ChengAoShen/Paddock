package nui_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// TestUI3Shots are the pictures of 0.0.22's interface work (界面), in
// Chinese at 1440, 1000 and a phone: NUI_SHOTS=<dir> go test ./nui -run
// TestUI3Shots. The start page and sidebar, the board's approvals panel
// opened by the needs-you badge, the ＋新建 menu's template area and its
// deadline row, the Overview's approval card, the report page, the
// Secretary with API keys only, the Chrome extension's pairing, the
// timeline's deadline, the phone's tabs, Me and Secretary row.
func TestUI3Shots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	sizes := []struct {
		name string
		w, h int
	}{{"1440", 1440, 900}, {"1000", 1000, 800}}
	app := func(t *testing.T, path string) (*nui.App, *sample.Mock) {
		a, b := newApp(t, path)
		nui.SetLang("zh")
		client.SetLanguage("zh", false)
		t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		return a, mockOf(t, b)
	}
	frames := func(tt *ui.Tester, n int) {
		for range n {
			tt.Frame()
		}
	}
	desk := func(t *testing.T, name, path string, prep func(*nui.App, *sample.Mock), act func(*nui.App, *ui.Tester)) {
		for _, s := range sizes {
			t.Run(name+"-"+s.name, func(t *testing.T) {
				a, m := app(t, path)
				if prep != nil {
					prep(a, m)
				}
				tt := ui.NewTesterWith(a.View, s.w, s.h, ui.TesterOptions{})
				tt.SetScale(2)
				frames(tt, 4)
				if act != nil {
					act(a, tt)
					frames(tt, 4)
				}
				shot(t, tt, filepath.Join(dir, "ui3-"+name+"-zh-"+s.name+".png"))
			})
		}
	}
	phone := func(t *testing.T, name, path string, prep func(*nui.App, *sample.Mock), act func(*nui.App, *ui.Tester)) {
		t.Run(name+"-phone", func(t *testing.T) {
			a, m := app(t, path)
			if prep != nil {
				prep(a, m)
			}
			pt := ui.NewTesterWith(a.PhoneView(path), 393, 852, ui.TesterOptions{})
			pt.SetScale(2)
			frames(pt, 4)
			if act != nil {
				act(a, pt)
				frames(pt, 4)
			}
			shot(t, pt, filepath.Join(dir, "ui3-"+name+"-zh-phone.png"))
		})
	}
	click := func(labels ...string) func(*nui.App, *ui.Tester) {
		return func(_ *nui.App, tt *ui.Tester) {
			for _, l := range labels {
				_ = tt.Click(l)
				frames(tt, 3)
			}
		}
	}

	// The start page and the sidebar (Devices on its own row).
	desk(t, "home", "", nil, nil)
	phone(t, "home", "/home", nil, nil)
	// The needs-you badge: the board with its approvals panel.
	desk(t, "needs", "/home", nil, func(a *nui.App, tt *ui.Tester) { a.OpenNeedsYou() })
	phone(t, "needs", nui.NeedsYouPath, nil, nil)
	// The Overview's approval row opens the approval card.
	desk(t, "needs-card", "/home", nil, click("rm -rf internal/auth/testdata/legacy"))
	// ＋新建: the list with the template area; New conversation with its
	// deadline row.
	desk(t, "new", "/board", nil, func(a *nui.App, tt *ui.Tester) { a.OpenNew(nui.NewAt{}) })
	desk(t, "new-conv", "/board", nil, func(a *nui.App, tt *ui.Tester) {
		a.OpenNew(nui.NewAt{Prompt: "把定价页改成三栏"})
		frames(tt, 3)
		_ = tt.Click(nui.T("Tomorrow 14:00"))
	})
	phone(t, "new-conv", "/board", nil, func(a *nui.App, tt *ui.Tester) { a.OpenNew(nui.NewAt{Prompt: "把定价页改成三栏"}) })
	// The report page: needs you, the reports, then the Secretary.
	reportsPrep := func(_ *nui.App, m *sample.Mock) { m.SetSecretary(true) }
	desk(t, "reports", "/reports", reportsPrep, nil)
	phone(t, "reports", "/reports", reportsPrep, nil)
	// The Secretary with API keys only: what it costs, a cheaper model.
	keyOnly := func(_ *nui.App, m *sample.Mock) { m.SetSecretaryBilling("key") }
	desk(t, "secretary-key", "/settings?section=bot", keyOnly, nil)
	phone(t, "secretary-key", "/settings?section=bot", keyOnly, nil)
	// The phone's Me and its Secretary row in Conversations.
	phone(t, "me", "/me", nil, nil)
	phone(t, "conversations", "/sessions", nil, nil)
	// The timeline's deadline on a task row.
	desk(t, "timeline-due", "/board?view=timeline", func(a *nui.App, m *sample.Mock) {
		w := a.Workspace()
		if w == nil || len(w.Tasks) == 0 {
			return
		}
		_, _ = m.CreateDeadline(t.Context(), client.Deadline{Title: w.Tasks[0].Title, DeadlineAt: time.Now().Add(90 * time.Minute), StartPolicy: "now",
			Status: "running", TeamID: w.Tasks[0].ID, TaskID: w.Tasks[0].ID})
		a.Refresh()
	}, nil)
}
