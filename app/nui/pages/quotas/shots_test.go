package quotas

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// printSample is the sample whose Claude account ran in -p mode.
type printSample struct{ *sample.Mock }

func (s printSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Accounts = append([]client.Account(nil), w.Accounts...)
	for i := range cp.Accounts {
		if cp.Accounts[i].ID == "claude/max" {
			cp.Accounts[i].RunMode = "print"
			cp.Accounts[i].RunNote = "Running in -p mode, which uses more of the plan"
		}
	}
	return &cp, err
}

// TestSubsShots renders the page to PNGs: SUBS_SHOTS=<dir>.
func TestSubsShots(t *testing.T) {
	dir := os.Getenv("SUBS_SHOTS")
	if dir == "" {
		t.Skip("SUBS_SHOTS not set")
	}
	for _, s := range []struct {
		name  string
		w, h  int
		phone bool
		path  string
	}{
		{"wide", 1440, 1000, false, "/quotas"},
		{"tall", 1440, 3400, false, "/quotas"},
		{"w1000", 1000, 1000, false, "/quotas"},
		{"mid", 1100, 1000, false, "/quotas"},
		{"phone", 393, 2600, true, "/quotas"},
		{"menu", 1100, 1400, false, "/quotas"},
		{"add", 1100, 900, false, "/quotas?add=1"},
		{"add-phone", 393, 852, true, "/quotas?add=1"},
	} {
		t.Run(s.name, func(t *testing.T) {
			client.SetLanguage("zh", false)
			nui.SyncReads = true
			t.Cleanup(func() { nui.SyncReads = false })

			b := nui.NewSourceBackend(printSample{sample.New(false)}, nui.Platform{Sample: true, Phone: s.phone, ShellVersion: "test"})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: s.path, Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
			view := a.View
			if s.phone {
				view = a.PhoneView(s.path)
			}
			tt := ui.NewTester(view, s.w, s.h)
			tt.SetScale(2)
			for range 4 {
				tt.Frame()
			}
			if s.name == "menu" {
				tt.Click("更多")
				for range 3 {
					tt.Frame()
				}
			}
			nuitest.SavePNG(t, filepath.Join(dir, "subs-"+s.name+".png"), tt.Image())
		})
	}
}

// TestAddShots renders the add sheet in each of its steps to PNGs:
// SUBS_SHOTS=<dir>.
func TestAddShots(t *testing.T) {
	dir := os.Getenv("SUBS_SHOTS")
	if dir == "" {
		t.Skip("SUBS_SHOTS not set")
	}
	urls := map[string]string{
		"claude":  "https://claude.ai/oauth/authorize?code=true&response_type=code&redirect_uri=http%3A%2F%2Flocalhost%3A54545%2Fcallback",
		"codex":   "https://auth.openai.com/oauth/authorize?client_id=app_EMoamEEZ73f0CkXaXp7hrann&response_type=code",
		"copilot": "https://github.com/login/device",
	}
	sign := func(kind, code string, paste bool) func(*nui.App) {
		return func(a *nui.App) {
			pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = kind, "signin"
			pageStateOf(a).addForm.sign = &client.SignIn{ID: "s1", Kind: kind, State: "waiting", Code: code, Paste: paste, URL: urls[kind]}
		}
	}
	steps := []struct {
		name string
		set  func(*nui.App)
	}{
		{"picker", func(*nui.App) {}},
		{"signin", func(a *nui.App) { pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "claude", "signin" }},
		{"waiting", sign("codex", "", false)},
		{"waiting-code", sign("copilot", "WDJB-MJHT", false)},
		{"waiting-paste", sign("claude", "", true)},
		{"program", func(a *nui.App) { pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "home-kimi", "signin" }},
		{"waiting-terminal", func(a *nui.App) {
			pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "home-droid", "signin"
			pageStateOf(a).addForm.sign = &client.SignIn{ID: "s1", Kind: "home-droid", State: "waiting", Terminal: true,
				Login: []string{"droid"}, Slash: "/login", Var: "FACTORY_HOME_OVERRIDE", Home: "/Users/you/.config/paddock/accounts/home-droid/20261215T080000Z"}
		}},
		{"failed", func(a *nui.App) {
			pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.way = "claude", "signin"
			pageStateOf(a).addForm.sign = &client.SignIn{ID: "s1", Kind: "claude", State: "failed", Message: "The sign-in took too long. Start again."}
		}},
		{"key-empty", func(a *nui.App) { pageStateOf(a).addForm.vendor = "deepseek" }},
		{"key-valid", func(a *nui.App) {
			pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.key = "deepseek", "sk-test-123"
		}},
		{"key-checking", func(a *nui.App) {
			pageStateOf(a).addForm.vendor, pageStateOf(a).addForm.key, pageStateOf(a).addForm.busy = "deepseek", "sk-test-123", true
		}},
	}
	for _, phone := range []bool{false, true} {
		for _, st := range steps {
			name, w, h := "add-"+st.name, 1440, 900
			if phone {
				name, w, h = name+"-phone", 393, 852
			}
			t.Run(name, func(t *testing.T) {
				client.SetLanguage("zh", false)
				nui.SyncReads = true
				t.Cleanup(func() { nui.SyncReads = false })

				b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
				t.Cleanup(func() { b.Close() })
				a := nui.New(b, nui.Options{Start: "/quotas?add=1", Sync: true})
				t.Cleanup(a.Close)
				a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
				view := a.View
				if phone {
					view = a.PhoneView("/quotas?add=1")
				}
				tt := ui.NewTester(view, w, h)
				tt.SetScale(2)
				for range 4 {
					tt.Frame()
				}
				for i := 0; i < 200 && len(pageStateOf(a).addForm.presets) == 0; i++ {
					tt.Frame()
					time.Sleep(5 * time.Millisecond)
				}
				st.set(a)
				for range 4 {
					tt.Frame()
				}
				nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
			})
		}
	}
}
