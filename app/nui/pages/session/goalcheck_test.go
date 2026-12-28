package session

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

// The goal dialog takes an optional check command, sent with the goal and
// shown again when the goal is edited; the strip says "Checking…" while
// it runs and how often it failed while the agent goes on.
func TestGoalCheck(t *testing.T) {
	a, m := newApp(t, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	_ = tt.Click("More")
	tt.Frame()
	if err := clickAll(tt, "More", "Set a goal…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Type("Ship passkeys")
	if !tt.HasText("Run in this folder; the goal is met only when it exits 0.") {
		t.Fatalf("no check field's small print in %q", tt.Texts())
	}
	f, ok := tt.AccessByRole(ui.RoleTextField, "Check command (optional)")
	if !ok {
		t.Fatalf("no check field in %q", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: f.Bounds.X + f.Bounds.W/2, Y: f.Bounds.Y + f.Bounds.H/2})
	tt.Type("go test ./...")
	if err := tt.Click("Set goal"); err != nil {
		t.Fatalf("%v in %q", err, tt.Texts())
	}
	frames(tt, 3)
	if g := detail(t, m, "a-backend").Goal; g == nil || g.Check != "go test ./..." {
		t.Fatalf("the check was not sent: %+v", g)
	}
	if err := tt.Click("Edit the goal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if f, ok := tt.AccessByRole(ui.RoleTextField, "Check command (optional)"); !ok || f.Value != "go test ./..." {
		t.Fatalf("editing lost the check: %+v", f)
	}

	for _, c := range []struct {
		g    client.Goal
		want string
	}{
		{client.Goal{Checking: true, Checks: 1}, "Checking…"},
		{client.Goal{Checks: 2}, "The check failed 2 times; the agent goes on"},
	} {
		g := c.g
		a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
			return with{m, func(d *client.SessionDetail) {
				g.Objective, g.Status, g.By, g.Check = "Ship passkeys", client.GoalRunning, client.GoalByPaddock, "go test ./..."
				d.Goal = &g
			}}
		}, "/session/a-backend", false)
		tt := window(t, a.View, 1440, 900)
		frames(tt, 2)
		if !tt.HasText(c.want) {
			t.Errorf("no %q in %q", c.want, tt.Texts())
		}
	}
}

// Pictures in Chinese (GOAL_SHOTS=dir): the dialog, and the strip while
// the check runs and after it failed, wide and narrow.
func TestGoalCheckShots(t *testing.T) {
	dir := os.Getenv("GOAL_SHOTS")
	if dir == "" {
		t.Skip("GOAL_SHOTS not set")
	}
	for _, s := range []struct {
		name string
		w    int
		g    *client.Goal
	}{
		{"goal-dialog-1440", 1440, nil},
		{"goal-dialog-520", 520, nil},
		{"goal-checking-1440", 1440, &client.Goal{Checking: true}},
		{"goal-failed-520", 520, &client.Goal{Checks: 2}},
		{"goal-paused-1440", 1440, &client.Goal{Status: client.GoalPaused, Reason: client.GoalReasonCheck, Checks: 10, Note: "FAIL: TestPasskeyLogin (0.02s)"}},
	} {
		t.Run(s.name, func(t *testing.T) {
			g := s.g
			a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
				return with{m, func(d *client.SessionDetail) {
					if g != nil {
						x := *g
						x.Objective, x.By, x.Check = "登录页支持通行密钥，测试全部通过", client.GoalByPaddock, "go test ./..."
						if x.Status == "" {
							x.Status = client.GoalRunning
						}
						d.Goal = &x
					}
				}}
			}, "/session/a-backend", false)
			nui.SetLang("zh")
			client.SetLanguage("zh", false)
			t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			tt := window(t, a.View, float32(s.w), 900)
			tt.SetScale(2)
			frames(tt, 3)
			if g == nil {
				showing(t, a, "a-backend").openGoal()
				frames(tt, 2)
				tt.Type("登录页支持通行密钥，测试全部通过")
			}
			frames(tt, 6)
			nuitest.SavePNG(t, filepath.Join(dir, s.name+".png"), tt.Image())
		})
	}
}
