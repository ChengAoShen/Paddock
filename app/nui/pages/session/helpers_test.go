package session

import (
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// views are the conversations shown, the last view of each by its app and
// id (onShown): what a test asks of a list or calls by hand.
var views = map[*nui.App]map[string]*convo{}

func init() {
	onShown = func(cv *convo) {
		if views[cv.app] == nil {
			views[cv.app] = map[string]*convo{}
		}
		views[cv.app][cv.id] = cv
	}
}

// showing is conversation id as it shows.
func showing(t testing.TB, a *nui.App, id string) *convo {
	t.Helper()
	cv := views[a][id]
	if cv == nil {
		t.Fatalf("%s does not show", id)
	}
	return cv
}

// newApp is the App over the sample workspace (standing still), loading
// synchronously so that a Tester sees the data at once.
func newApp(t testing.TB, start string, phone bool) (*nui.App, *sample.Mock) {
	t.Helper()
	return newAppOn(t, func(m *sample.Mock) client.Source { return m }, start, phone)
}

// newAppOn is newApp over a source of the test's. The tests read a
// conversation's work: its finished turns are open (the folding tests turn
// it back off).
func newAppOn(t testing.TB, mk func(*sample.Mock) client.Source, start string, phone bool) (*nui.App, *sample.Mock) {
	t.Helper()
	was := nui.SyncReads
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = was })
	m := sample.New(false)
	a, _ := nuitest.App(t, mk(m), "en", start, nui.Platform{Sample: true, ShellVersion: "test", Phone: phone})
	a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = true })
	t.Cleanup(func() { delete(views, a) })
	return a, m
}

func detail(t testing.TB, m *sample.Mock, id string) *client.SessionDetail {
	t.Helper()
	d, err := m.Session(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// window shows view w by h, the clock at the sample's now.
func window(t testing.TB, view func(), w, h float32, o ...ui.TesterOptions) *ui.Tester {
	t.Helper()
	var opts ui.TesterOptions
	if len(o) > 0 {
		opts = o[0]
	}
	opts.Now = time.Now()
	return nuitest.Window(t, view, w, h, opts)
}

// win shows the app's window (a phone's: the conversation id in a tab).
func win(t testing.TB, a *nui.App, w, h float32) *ui.Tester {
	t.Helper()
	return window(t, a.View, w, h)
}

func phoneWin(t testing.TB, a *nui.App, id string) *ui.Tester {
	t.Helper()
	return window(t, a.PhoneView("/session/"+id), 402, 874)
}

// draft is what is typed in conversation id's composer; setDraft types it.
func draft(a *nui.App, id string) string { return stateOf(a, id).comp.text.Peek() }

// attached are its attachments.
func attached(a *nui.App, id string) []nui.Attachment { return stateOf(a, id).comp.ats.List.Peek() }

// menu clicks the button more, then each of path in the menus it opens.
func menu(t testing.TB, tt *ui.Tester, more string, path ...string) {
	t.Helper()
	nuitest.Click(t, tt, append([]string{more}, path...)...)
}

// textWith is the first text shown that has s in it.
func textWith(tt *ui.Tester, s string) string {
	for _, x := range tt.Texts() {
		if strings.Contains(x, s) {
			return x
		}
	}
	return ""
}

// has says whether s is shown, whole.
func has(tt *ui.Tester, s string) bool { return slices.Contains(tt.Texts(), s) }

// shotsDir is where the pictures go, "" for none (NUI_SHOTS).
func shotsDir() string { return os.Getenv("NUI_SHOTS") }

// cmdClickAt is a ⌘-click at a point of the window.
func cmdClickAt(tt *ui.Tester, at ui.Point) {
	tt.HoldModifiers(ui.Cmd)
	tt.ClickAt(at)
	tt.HoldModifiers(0)
	tt.Frame()
}

// menuTexts are the lines of the menus open (on a phone, of the sheet).
func menuTexts(tt *ui.Tester) []string {
	in := map[uint64]bool{}
	var out []string
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleMenu {
			in[uint64(x.ID)] = true
		} else if in[uint64(x.ParentID)] {
			in[uint64(x.ID)] = true
			if x.Name != "" && !slices.Contains(out, x.Name) {
				out = append(out, x.Name)
			}
		}
	}
	return out
}

// clickAll clicks each of path, as the menus it opens come.
func clickAll(tt *ui.Tester, path ...string) error {
	for _, s := range path {
		err := tt.Click(s)
		for range 12 { // further down a phone's sheet
			if err == nil {
				break
			}
			for _, x := range tt.AccessAll() {
				if x.Role == ui.RoleMenu {
					tt.Scroll(ui.Point{X: x.Bounds.X + x.Bounds.W/2, Y: x.Bounds.Y + x.Bounds.H/2}, 0, 80)
					break
				}
			}
			nuitest.Settle(tt)
			err = tt.Click(s)
		}
		if err != nil {
			return err
		}
		nuitest.Settle(tt)
	}
	return nil
}

// sideShows says whether the App's side panel is open.
func sideShows(a *nui.App) bool { return panelsOf(a).side.Peek() != "" }

// subColumnID is the column id of the card item of parent's conversation, as
// they were made before 0.0.22.
func subColumnID(parent, item string) string {
	esc := func(s string) string { return strings.ReplaceAll(url.PathEscape(s), "~", "%7E") }
	return subColPrefix + esc(parent) + "~" + esc(item)
}

// asyncApp is an App that reads in the background, as the real one does,
// and its window; until runs what comes back until ok.
func asyncApp(t *testing.T, src client.Source, start string) (a *nui.App, tt *ui.Tester, until func(what string, ok func() bool)) {
	t.Helper()
	nuitest.SetLang(t, "en")
	was := nui.SyncReads
	nui.SyncReads = false
	updates := make(chan func(), 1024)
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a = nui.New(b, nui.Options{Start: start})
	a.Attach(func(f func()) { updates <- f })
	t.Cleanup(func() { a.Close(); b.Close(); nui.SyncReads = was; delete(views, a) })
	tt = window(t, a.View, 1440, 1600)
	until = func(what string, ok func() bool) {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for !ok() {
			select {
			case f := <-updates:
				f()
				tt.Frame()
			case <-time.After(2 * time.Millisecond):
				tt.Frame() // the clock goes on
			case <-timeout:
				t.Fatalf("%s: %q", what, tt.Texts())
			}
		}
		nuitest.Settle(tt)
	}
	return a, tt, until
}
