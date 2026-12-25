package nui_test

import (
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// updatedShell is a shell whose updater installed a version in the
// background.
type updatedShell struct {
	*nui.SourceBackend
	available, installed, stops string
	restarted                   int
}

func (s *updatedShell) AvailableShellVersion() string { return s.available }
func (s *updatedShell) CheckShellUpdate() error       { return nil }
func (s *updatedShell) InstalledShellVersion() string { return s.installed }
func (s *updatedShell) RestartStops() string          { return s.stops }
func (s *updatedShell) RestartShell()                 { s.restarted++ }

// A version installed in the background is said in the sidebar, where a
// new version is, with a button that restarts: at once, or when that
// stops something, after saying so. A phone never shows it.
func TestInstalledVersionNotice(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		t.Run(lang, func(t *testing.T) {
			nuitest.SetLang(t, lang)
			b := &updatedShell{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"}), available: "0.0.28"}
			st := b.Settings()
			st.Language = lang
			b.SaveSettings(st)
			a := nui.New(b, nui.Options{Start: "/home", Sync: true})
			t.Cleanup(func() { a.Close(); b.Close() })
			tt := nuitest.Window(t, a.View, 1440, 900)
			installed := nui.T("Paddock {0} is installed. Restart to use it.", "0.0.28")
			if lang == "zh" && installed != "新版本 0.0.28 已装好，重启生效" {
				t.Errorf("zh: %q", installed)
			}
			nuitest.Want(t, tt, nui.T("Paddock {0} available", "0.0.28"))
			nuitest.Gone(t, tt, installed)

			b.installed = "0.0.28"
			a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = true }) // the shell tells of it as a settings change
			nuitest.Settle(tt)
			nuitest.Want(t, tt, installed)
			nuitest.Gone(t, tt, nui.T("Paddock {0} available", "0.0.28"))
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "installed-"+lang)

			now := nui.T("Restart now")
			b.stops = "2 agents stop for now."
			nuitest.Click(t, tt, now)
			nuitest.Want(t, tt, nui.T("Restart into Paddock {0}?", "0.0.28"), b.stops)
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "installed-ask-"+lang)
			if b.restarted != 0 {
				t.Fatal("it restarted before the answer")
			}
			nuitest.Click(t, tt, nui.T("Later"))
			nuitest.Gone(t, tt, b.stops)
			nuitest.Click(t, tt, now)
			tt.Key(0, ui.KeyEnter)
			nuitest.Settle(tt)
			if b.restarted != 1 {
				t.Fatalf("answered: restarted %d times", b.restarted)
			}
			b.stops = ""
			nuitest.Click(t, tt, now)
			if b.restarted != 2 {
				t.Errorf("nothing to stop: restarted %d times, want at once", b.restarted)
			}
			if u := tt.Untracked(); len(u) != 0 {
				t.Errorf("read once: %v", u)
			}
			nuitest.Click(t, tt, nui.T("Hide sidebar"))
			nuitest.Want(t, tt, installed+" · "+now)
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "installed-rail-"+lang)
		})
	}
	b := &updatedShell{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Phone: true, Sample: true, ShellVersion: "test"}), installed: "0.0.28"}
	a := nui.New(b, nui.Options{Start: "/me", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	nuitest.Gone(t, nuitest.Window(t, a.PhoneView("/me"), 402, 874), nui.T("Restart now"))
}
