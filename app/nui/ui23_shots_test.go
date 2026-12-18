package nui_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// bareSample is the sample with nothing in it: no conversation, no account
// in the pool, no request routed yet.
type bareSample struct{ *sample.Mock }

func (b bareSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := b.Mock.Workspace(ctx)
	if w != nil {
		w.Projects, w.Tasks, w.Agents, w.Approvals, w.Messages = nil, nil, nil, nil, nil
		w.Accounts, w.OwnLogins, w.RouteLog, w.Flow = nil, nil, nil, nil
	}
	return w, err
}

// TestUI23Shots renders the pages the owner asked to shrink after trying
// 0.0.23 (Chinese, 1440×900): the Overview with no account, Routing with no
// request, Reports, and a conversation's top bar:
// UI23_SHOTS=<dir> go test ./nui -run TestUI23Shots.
func TestUI23Shots(t *testing.T) {
	dir := os.Getenv("UI23_SHOTS")
	if dir == "" {
		t.Skip("UI23_SHOTS not set")
	}
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false; nui.SetLang("en") })
	shot := func(b nui.Backend, path, name string) {
		nui.SetLang("zh")
		client.SetLanguage("zh", true)
		a := nui.New(b, nui.Options{Start: path, Sync: true})
		t.Cleanup(a.Close)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.View, 1440, 900)
		for range 6 {
			tt.Frame()
		}
		nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
	}
	bare := nui.NewSourceBackend(bareSample{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	full := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { bare.Close(); full.Close() })
	shot(bare, "/home", "home-no-account")
	shot(bare, "/routing", "routing-empty")
	shot(bare, "/reports", "reports-quiet")
	shot(full, "/home", "home")
	shot(full, "/reports", "reports")
	shot(full, "/quotas", "quotas")
	shot(full, "/session/a-backend", "session")
	// Linux's ☰ menu, drawn in the window
	undo := nui.SetAppMenuOS("linux")
	defer undo()
	mb := &menuBackend{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})}
	t.Cleanup(func() { mb.Close() })
	a := nui.New(mb, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(a.Close)
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if err := tt.Click(nui.T("Menu")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	_ = tt.Click("File")
	for range 3 {
		tt.Frame()
	}
	nuitest.SavePNG(t, filepath.Join(dir, "linux-menu.png"), tt.Image())
}

// TestUI23Sweep draws the desktop pages and the phone's in Chinese and
// lists, for each, two texts side by side (or one right under the other)
// where one says the other again: UI23_SWEEP=<dir> go test ./nui -run
// TestUI23Sweep -v.
func TestUI23Sweep(t *testing.T) {
	dir := os.Getenv("UI23_SWEEP")
	if dir == "" {
		t.Skip("UI23_SWEEP not set")
	}
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false; nui.SetLang("en") })
	check := func(name string, tt *ui.Tester) {
		nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
		var items []ui.AccessInfo
		for _, x := range tt.AccessAll() {
			if x.Name != "" && x.Bounds.W > 0 && x.Bounds.H > 0 && x.Bounds.H < 60 && len([]rune(x.Name)) >= 2 && len([]rune(x.Name)) < 40 {
				items = append(items, x)
			}
		}
		seen := map[string]bool{}
		for i, x := range items {
			for _, y := range items[i+1:] {
				if x.Bounds == y.Bounds || strings.TrimFunc(x.Name, unicode.IsDigit) == "" {
					continue
				}
				in := func(a, b ui.Rect) bool {
					return a.X >= b.X-1 && a.Y >= b.Y-1 && a.X+a.W <= b.X+b.W+1 && a.Y+a.H <= b.Y+b.H+1
				}
				if in(x.Bounds, y.Bounds) || in(y.Bounds, x.Bounds) {
					continue
				}
				cy := func(r ui.Rect) float32 { return r.Y + r.H/2 }
				dy, dx := cy(x.Bounds)-cy(y.Bounds), x.Bounds.X-y.Bounds.X
				row := dy > -8 && dy < 8 && dx > -420 && dx < 420
				col := dx > -4 && dx < 4 && dy > -44 && dy < 44
				if !row && !col {
					continue
				}
				a, b := x.Name, y.Name
				if strings.Contains(a, b) || strings.Contains(b, a) || strings.Contains(a, strings.TrimPrefix(b, "没")) && strings.HasPrefix(b, "没") || strings.Contains(b, strings.TrimPrefix(a, "没")) && strings.HasPrefix(a, "没") {
					k := a + "|" + b
					if !seen[k] {
						seen[k] = true
						t.Logf("%s: %q @%.0f,%.0f  ~  %q @%.0f,%.0f", name, a, x.Bounds.X, x.Bounds.Y, b, y.Bounds.X, y.Bounds.Y)
					}
				}
			}
		}
	}
	desk := []string{"/home", "/reports", "/board", "/board?view=timeline", "/board?view=graph", "/sessions", "/plan", "/deliverables", "/quotas", "/routing", "/agents", "/library", "/devices", "/settings", "/settings?section=secretary", "/settings?section=privacy", "/session/a-backend", "/onboarding"}
	for _, src := range []struct {
		name string
		s    client.Source
	}{{"full", sample.New(false)}, {"bare", bareSample{sample.New(false)}}} {
		b := nui.NewSourceBackend(src.s, nui.Platform{Sample: true, ShellVersion: "test"})
		t.Cleanup(func() { b.Close() })
		for _, path := range desk {
			nui.SetLang("zh")
			client.SetLanguage("zh", true)
			a := nui.New(b, nui.Options{Start: path, Sync: true})
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			tt := ui.NewTester(a.View, 1440, 1400)
			for range 6 {
				tt.Frame()
			}
			check(src.name+"-desk"+strings.NewReplacer("/", "-", "?", "-", "=", "-").Replace(path), tt)
			a.Close()
		}
		for _, path := range []string{"/home", "/board", "/sessions", "/quotas", "/routing", "/reports", "/me", "/session/a-backend", "/plan", "/settings"} {
			a, _ := newPhone(t, src.s, true, path)
			a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
			nui.SetLang("zh")
			client.SetLanguage("zh", true)
			tt := phoneTester(a, path)
			check(src.name+"-phone"+strings.NewReplacer("/", "-", "?", "-", "=", "-").Replace(path), tt)
		}
	}
}
