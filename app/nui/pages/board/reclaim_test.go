package board

import (
	"context"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"

	"github.com/egoist/mygo/ui"
)

type reclaimSource struct {
	*sample.Mock
	agentd *client.Agentd
}

func (s *reclaimSource) CloseIdleMembers(ctx context.Context, team string) error {
	return s.agentd.CloseIdleMembers(ctx, team)
}

func (s *reclaimSource) CloseIdle(ctx context.Context, team string) (int, error) {
	return s.agentd.CloseIdle(ctx, team)
}

func (s *reclaimSource) DismissMember(ctx context.Context, team, session string) error {
	return s.agentd.DismissMember(ctx, team, session)
}

func TestCloseAllIdleCallsHub(t *testing.T) {
	client.SetLanguage("en", true)
	nui.SetLang("en")
	calls := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.Method + " " + r.URL.Path
		w.Write([]byte(`{"sessions":[]}`))
	}))
	defer server.Close()
	source := &reclaimSource{sample.New(false), &client.Agentd{Base: server.URL, HTTP: server.Client()}}
	backend := nui.NewSourceBackend(source, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { backend.Close() })
	app := nui.New(backend, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(app.Close)
	tester := ui.NewTester(app.View, 1440, 900)
	for range 5 {
		tester.Frame()
	}
	if err := tester.Click("Close all idle"); err != nil {
		t.Fatalf("%v: %q", err, tester.Texts())
	}
	select {
	case got := <-calls:
		if !strings.HasPrefix(got, "POST /v1/teams/t-") || !strings.HasSuffix(got, "/sleep-idle") {
			t.Fatalf("unexpected request %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("board action did not call Hub")
	}
}

// failingCloser is a sample whose Hub refuses to close the idle members.
type failingCloser struct{ *sample.Mock }

func (s *failingCloser) CloseIdle(ctx context.Context, team string) (int, error) {
	return 0, errors.New("the Hub said no")
}

func (s *failingCloser) CloseIdleMembers(ctx context.Context, team string) error {
	_, err := s.CloseIdle(ctx, team)
	return err
}

// phoneBoardTester is the phone's board of a source, a team's card open, under
// an iPhone's bars (the status bar above, the tab bar below).
func phoneBoardTester(t *testing.T, source client.Source, team client.Task) *ui.Tester {
	t.Helper()
	client.SetLanguage("en", true)
	nui.SetLang("en")
	backend := nui.NewSourceBackend(source, nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	t.Cleanup(func() { backend.Close() })
	app := nui.New(backend, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(app.Close)
	tt := ui.NewTesterWith(app.PhoneView("/board"), 402, 874, ui.TesterOptions{})
	tt.SetInsets(62, 0, 83, 0)
	for range 6 {
		tt.Frame()
	}
	if !pageStateOf(app).st.open[team.ID] {
		tap(t, tt, team.Title)
	}
	t.Cleanup(func() { delete(pageStateOf(app).st.open, team.ID) })
	return tt
}

// tap is a finger's tap on the middle of what is named (or says) name,
// scrolled into the screen first.
func tap(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	var r ui.Rect
	for range 12 {
		a, ok := named(tt, name)
		if !ok {
			t.Fatalf("no %q: %q", name, tt.Texts())
		}
		r = a.Bounds
		y := r.Y + r.H/2
		if y > 874-83-30 {
			tt.Scroll(200, 400, 0, min(y-400, 300))
		} else if y < 62+30 {
			tt.Scroll(200, 400, 0, -min(400-y, 300))
		} else {
			break
		}
		tt.Frame()
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.UsePointer(ui.PointerTouch, 1)
	tt.ClickAt(x, y)
	for range 4 {
		tt.Frame()
	}
}

// named is the last element of the screen with a name: a team's title
// names its approvals above the board too, and its card comes after.
func named(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	var found ui.AccessInfo
	ok := false
	for _, a := range tt.AccessAll() {
		if a.Name == name && a.Role == ui.RoleButton {
			found, ok = a, true
		}
	}
	return found, ok
}

// says waits for a toast and checks it shows clear of the phone's bars.
func says(t *testing.T, tt *ui.Tester, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !tt.HasText(want) {
		if time.Now().After(deadline) {
			t.Fatalf("no answer %q: %q", want, tt.Texts())
		}
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	r, _ := tt.Find(want)
	if r.Y < 62 || r.Y+r.H > 874-83 {
		t.Fatalf("the answer %q is under the phone's bars: %+v", want, r)
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		f, _ := os.Create(filepath.Join(dir, "phone-close-idle-"+strings.ReplaceAll(strings.ToLower(want), " ", "-")+".png"))
		png.Encode(f, tt.Image())
		f.Close()
	}
}

// idleTeam is a team of the sample with members that idle, and how many.
func idleTeam(t *testing.T, m *sample.Mock) (client.Task, int) {
	t.Helper()
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range w.Tasks {
		n := 0
		for _, a := range w.Agents {
			if a.TaskID == task.ID && a.ParentID != "" && a.Status == client.StatusIdle &&
				a.Role != client.RoleLead && a.Role != client.RoleSubagent && a.Role != client.RoleAdvisor {
				n++
			}
		}
		if n > 0 && task.Lead != "" {
			return task, n
		}
	}
	t.Fatal("the sample has no team with an idle member")
	return client.Task{}, 0
}

// On a phone "Close all idle" is tapped with a finger, under the team
// card's head, and always answers: how many it closed, that there was
// none to close, or why it could not. It said nothing either way, so the
// button looked dead.
func TestPhoneCloseAllIdleAnswers(t *testing.T) {
	m := sample.New(false)
	team, n := idleTeam(t, m)
	tt := phoneBoardTester(t, m, team)
	b, ok := named(tt, "Close all idle")
	if !ok {
		t.Fatalf("no button in the open card: %q", tt.Texts())
	}
	if b.Bounds.H < 44 {
		t.Fatalf("the button is %v high, under a finger's 44", b.Bounds.H)
	}
	head, _ := named(tt, team.Title)
	if head.Bounds.Y+head.Bounds.H > b.Bounds.Y {
		t.Fatalf("the card's head %+v is over the button %+v", head.Bounds, b.Bounds)
	}
	tap(t, tt, "Close all idle")
	says(t, tt, nui.ClosedIdleText(n))
	if _, ok := named(tt, "Close all idle"); !ok {
		t.Fatalf("the tap closed the card: %q", tt.Texts())
	}
	w, _ := m.Workspace(context.Background())
	for _, a := range w.Agents {
		if a.TaskID == team.ID && a.Status == client.StatusIdle && a.ParentID != "" && a.Role == "" {
			t.Fatalf("%s still idles", a.ID)
		}
	}
	// Nothing left to close: it says so.
	tap(t, tt, "Close all idle")
	says(t, tt, "No idle members to close")
}

func TestPhoneCloseAllIdleSaysWhyItFailed(t *testing.T) {
	m := sample.New(false)
	team, _ := idleTeam(t, m)
	tt := phoneBoardTester(t, &failingCloser{m}, team)
	tap(t, tt, "Close all idle")
	says(t, tt, "the Hub said no")
}
