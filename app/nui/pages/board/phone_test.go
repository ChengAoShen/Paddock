package board

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

func onPhone(t *testing.T, src client.Source, lang, path string, w float32) (*nui.App, *ui.Tester) {
	t.Helper()
	a, _ := nuitest.App(t, src, lang, path, nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	return a, nuitest.Window(t, a.PhoneView(path), w, 874)
}

// Teams begins with what needs the person, one number and three rows; a row
// opens it on a sheet, All has the rest; then the projects' teams, each
// saying what it waits for. Every row is a finger high, on the narrowest
// phone too.
func TestPhoneTeams(t *testing.T) {
	for _, w := range []float32{402, 360} {
		a, tt := onPhone(t, sample.New(false), "en", "/board", w)
		n := client.NeedsYouOf(a.Workspace())
		nuitest.Want(t, tt, "Needs you", "Remove the old login fixtures", "Dangerous", "Passkey sign-in for the web app", "6 wait for you · ")
		if tt.HasText("npm install") {
			t.Error("more than three of what needs the person show")
		}
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleButton && e.Bounds.H > 0 && (e.Bounds.H < nui.PhoneTap || e.Bounds.X < 0 || e.Bounds.X+e.Bounds.W > w) {
				t.Errorf("%v wide: %q is %v", w, e.Name, e.Bounds)
			}
		}
		nuitest.Click(t, tt, "Remove the old login fixtures")
		nuitest.Want(t, tt, "Allow once", nui.T("Item {0} of {1}", 1, n))
		nuitest.Click(t, tt, "Close", "Needs you")
		nuitest.Want(t, tt, "Run npm install", "Back")
	}
}

// A read with nothing new makes nothing, and leaves the page where it was
// scrolled to.
func TestPhoneTeamsStill(t *testing.T) {
	a, tt := onPhone(t, sample.New(false), "en", "/board", 402)
	tt.Scroll(ui.Point{X: 200, Y: 500}, 0, 200)
	nuitest.Settle(tt)
	at, _ := tt.Find("Research")
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
	if now, _ := tt.Find("Research"); now != at {
		t.Errorf("it moved from %v to %v", at, now)
	}
}

// quiet is the sample with nothing waiting, and nothing in it.
type quiet struct{ *sample.Mock }

func (s quiet) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Attention, cp.Approvals = nil, nil
		w = &cp
	}
	return w, err
}

// With nothing waiting the card is not there, and All says so.
func TestPhoneNothingNeedsYou(t *testing.T) {
	_, tt := onPhone(t, quiet{sample.New(false)}, "en", "/board", 402)
	nuitest.Gone(t, tt, "Needs you")
	nuitest.Want(t, tt, "Passkey sign-in for the web app")
	_, tt = onPhone(t, quiet{sample.New(false)}, "en", "/board?view=needs", 402)
	nuitest.Want(t, tt, "Nothing needs you now")
}

// A "needs you" badge lands on Teams whatever view was open.
func TestPhoneNeedsBadge(t *testing.T) {
	a, tt := onPhone(t, sample.New(false), "en", "/board?view=timeline", 402)
	a.TabChosen("/board?view=timeline")
	a.OpenNeedsYou()
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Needs you", "Remove the old login fixtures")
}

// The project filter is a sheet; a line says it is on and takes it off.
func TestPhoneFilter(t *testing.T) {
	a, tt := onPhone(t, sample.New(false), "en", "/board?view=timeline", 402)
	nuitest.Want(t, tt, "Last 2 hours", "Coordinator", "Round 3")
	nuitest.Click(t, tt, "Filters", "Research")
	a.Refresh()
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "All projects") // still open
	nuitest.Click(t, tt, "Close")
	nuitest.Want(t, tt, "Only Research", "Round 3")
	nuitest.Gone(t, tt, "Coordinator")
	nuitest.Click(t, tt, "Show all projects")
	nuitest.Want(t, tt, "Coordinator")
}

// The timeline's bars are parts of the range, in it, and a longer range has
// the work before the last two hours.
func TestPhoneLanes(t *testing.T) {
	m := sample.New(false)
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	lanes := func(from time.Time) (n int) {
		for _, team := range phoneLanes(w, w.Agents, from, now, func(client.Agent) nui.StateKind { return nui.MarkNone }) {
			for _, l := range team.lanes {
				n++
				for _, b := range l.bars {
					if b.from < 0 || b.to > 1 || b.to < b.from {
						t.Errorf("%s: %+v is out of the range", l.name, b)
					}
				}
			}
		}
		return n
	}
	two, week := lanes(now.Add(-2*time.Hour)), lanes(now.Add(-7*24*time.Hour))
	if two == 0 || week <= two {
		t.Errorf("%d lanes in two hours, %d in a week", two, week)
	}
}
