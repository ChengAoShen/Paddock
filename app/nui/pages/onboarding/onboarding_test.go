package onboarding

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

// shell is the desktop shell: it makes pairing codes for phones and joins
// a network with a link.
type shell struct {
	*nui.SourceBackend
	joined []string
}

func (s *shell) CreatePairingOffer(string) (*nui.PairingOffer, error) {
	return &nui.PairingOffer{URL: "paddock://pair?o=test"}, nil
}
func (s *shell) SetDevicePerm(string, string) error { return nil }
func (s *shell) RevokeDevice(string) error          { return nil }
func (s *shell) ScanPairingCode() error             { return nil }
func (s *shell) PairWith(link string) (string, error) {
	s.joined = append(s.joined, link)
	return "Studio Mac", nil
}

func welcomed(t *testing.T, src client.Source, lang string, pf nui.Platform, w, h float32) (*nui.App, *shell, *ui.Tester) {
	t.Helper()
	nuitest.SetLang(t, lang)
	b := &shell{SourceBackend: nui.NewSourceBackend(src, pf)}
	b.SaveSettings(func() nui.Settings {
		x := b.Settings()
		x.Onboarded, x.Language, x.Source = false, lang, live
		return x
	}())
	a := nui.New(b, nui.Options{Start: "/onboarding", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	view := a.View
	if pf.Phone {
		view = a.PhoneView("/onboarding")
	}
	return a, b, nuitest.Window(t, view, w, h)
}

var desk = nui.Platform{Sample: true, ShellVersion: "test"}

// There is no sidebar while the welcome shows, nor another way out; each
// step is reached, back and forward; skipping to the end lands on the
// Overview, once and for all.
func TestStepsOnAComputer(t *testing.T) {
	a, _, tt := welcomed(t, sample.New(false), "en", desk, 1440, 900)
	if u := tt.Untracked(); len(u) != 0 {
		t.Errorf("read once: %v", u)
	}
	nuitest.Want(t, tt, "Your agents, one team")
	nuitest.Gone(t, tt, "Main navigation", "Show sidebar", "Hide sidebar", "Back", "Search")
	nuitest.Click(t, tt, "Continue")
	nuitest.Want(t, tt, "Where do your agents run?", "You can change this later on the Devices page.", "Use this machine", "Join a network")
	nuitest.Click(t, tt, "Back")
	nuitest.Want(t, tt, "Your agents, one team")
	nuitest.Click(t, tt, "Continue", "Start")
	nuitest.Want(t, tt, "Pair your phone", "Done")
	nuitest.Click(t, tt, "Skip")
	nuitest.Want(t, tt, "Start your first task", "Agent program", "Project")
	nuitest.Click(t, tt, "Back")
	nuitest.Want(t, tt, "Pair your phone")
	nuitest.Click(t, tt, "Done")
	if a.Settings().Onboarded {
		t.Error("onboarded before the end")
	}
	nuitest.Click(t, tt, "Skip")
	if p := a.Router.Path(); p != "/home" || !a.Settings().Onboarded {
		t.Errorf("it ends at %s, onboarded %v", p, a.Settings().Onboarded)
	}
	nuitest.Want(t, tt, "Main navigation")
}

// A first task started ends the welcome in its conversation.
func TestFirstTask(t *testing.T) {
	a, _, tt := welcomed(t, sample.New(false), "en", desk, 1440, 1000)
	nuitest.Click(t, tt, "Continue", "Start", "Skip", "Start")
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") || !a.Settings().Onboarded {
		t.Errorf("at %s, onboarded %v", p, a.Settings().Onboarded)
	}
}

// Joining a network asks for its link, says what is wrong with one, and
// needs no phone or first task; the sample neither.
func TestJoinAndSample(t *testing.T) {
	a, b, tt := welcomed(t, sample.New(false), "en", desk, 1440, 900)
	nuitest.Click(t, tt, "Continue", "Join a network", "Start")
	nuitest.Want(t, tt, "Paste the pairing link from the other machine first.")
	nuitest.Click(t, tt, "paddock://pair?o=…")
	tt.Type("paddock://pair?o=abc")
	nuitest.Click(t, tt, "Start")
	if !slices.Equal(b.joined, []string{"paddock://pair?o=abc"}) || a.Router.Path() != "/home" {
		t.Errorf("joined %q, at %s", b.joined, a.Router.Path())
	}
	a, _, tt = welcomed(t, sample.New(false), "en", desk, 1440, 900)
	nuitest.Click(t, tt, "Continue", "Look around a sample workspace first", "Start")
	if p := a.Router.Path(); p != "/home" {
		t.Errorf("the sample opens at %s", p)
	}
}

// A phone pairs with a scan or a pasted link, or looks around, within its
// width; paired from elsewhere, the welcome is over.
func TestPhone(t *testing.T) {
	pf := desk
	pf.Phone = true
	a, _, tt := welcomed(t, sample.New(false), "en", pf, 402, 874)
	nuitest.Click(t, tt, "Continue")
	nuitest.Want(t, tt, "Pair with a Hub", "Look around first", "Scan code", "You can change this later under Me.")
	nuitest.Click(t, tt, "Or paste a pairing link")
	nuitest.Want(t, tt, "Pair", "Use camera instead")
	for _, e := range tt.AccessAll() {
		if e.Bounds.X < 0 || e.Bounds.X+e.Bounds.W > 402 {
			t.Errorf("%q runs out of the phone: %v", e.Name, e.Bounds)
		}
	}
	nuitest.Click(t, tt, "Back")
	nuitest.Want(t, tt, "Your agents, one team")
	nuitest.Click(t, tt, "Continue", "Look around first", "Start")
	nuitest.Gone(t, tt, "Where do your agents run?") // a tab's own router: not a.Router
	if !a.Settings().Onboarded {
		t.Error("not onboarded")
	}
	a, _, tt = welcomed(t, sample.New(false), "en", pf, 402, 874)
	a.SaveSettings(func(x *nui.Settings) { x.Onboarded = true })
	nuitest.Settle(tt)
	nuitest.Gone(t, tt, "Your agents, one team")
}

// Opened again on a device already set up, the welcome stays.
func TestOpenedAgain(t *testing.T) {
	for _, phone := range []bool{false, true} {
		pf := desk
		pf.Phone = phone
		a, _ := nuitest.App(t, sample.New(false), "en", "/onboarding", pf)
		a.SaveSettings(func(x *nui.Settings) { x.Onboarded = true })
		view := a.View
		if phone {
			view = a.PhoneView("/onboarding")
		}
		nuitest.Want(t, nuitest.Window(t, view, 402, 874), "Your agents, one team")
	}
}

// The steps in Chinese, on a computer and a phone, and in the dark;
// pictures with NUI_SHOTS=<dir>.
func TestOnboardingShots(t *testing.T) {
	for _, x := range []struct {
		name  string
		phone bool
		theme string
		w, h  float32
	}{{"1440", false, "light", 1440, 900}, {"dark", false, "dark", 1000, 800}, {"phone", true, "light", 402, 874}} {
		t.Run(x.name, func(t *testing.T) {
			pf := desk
			pf.Phone = x.phone
			a, _, tt := welcomed(t, sample.New(false), "zh", pf, x.w, x.h)
			a.SaveSettings(func(st *nui.Settings) { st.Theme = x.theme })
			nuitest.Settle(tt)
			for _, step := range []string{"Continue", "Start", "Skip", ""} {
				at := map[string]string{"Continue": "1-intro", "Start": "2-where", "Skip": "3-phone", "": "4-task"}[step]
				nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "onb-"+x.name+"-"+at)
				if x.phone && step == "Start" {
					return
				}
				if step != "" {
					nuitest.Click(t, tt, nui.T(step))
				}
			}
		})
	}
}
