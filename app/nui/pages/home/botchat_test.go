package home

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
)

// The default computer layout (0.0.23, draft A): the Secretary down the
// left (cols 1–2, five rows), the reports at the top right (cols 3–6, two
// rows), Needs you and Quota under them; Organization, Request routes,
// Running and Plan one row of tiles at the bottom. A stored layout is
// left alone; only nothing stored, and Reset, give the default.
func TestDefaultDeskLayout(t *testing.T) {
	want := []grid.Placement{
		at("bot", 0, 0, 2, 5),
		at("reports", 2, 0, 4, 2),
		at("needs", 2, 2, 2, 2), at("quota", 4, 2, 2, 2),
		at("org", 2, 4, 1, 1), at("routes", 3, 4, 1, 1), at("running", 4, 4, 1, 1), at("plan", 5, 4, 1, 1),
	}
	if got := defaultDesk(); !slices.Equal(got, want) {
		t.Fatalf("default: %+v", got)
	}
	noOverlap(t, defaultDesk(), deskCols)
	saved := []grid.Placement{at("quota", 0, 0, 1, 1)}
	s := nui.Settings{}
	withLayout(&s, false, saved)
	if l := layoutOf(s, false); !slices.Equal(l, grid.Fit(slices.Clone(saved), deskCols)) {
		t.Fatalf("saved layout changed: %+v", l)
	}
	resetLayout(&s, false)
	if l := layoutOf(s, false); !slices.Equal(l, grid.Fit(defaultDesk(), deskCols)) {
		t.Fatalf("reset: %+v", l)
	}
	// The phone's default is draft D (0.0.23): needs-you and quotas,
	// running, plan; no Secretary, no reports.
	if got := defaultPhone(); got[0].Kind != "needs" || len(got) != 4 || grid.Rows(got) != 6 {
		t.Fatalf("phone default changed: %+v", got)
	}
}

func botOnHome(t *testing.T) (*nui.App, *sample.Mock, *ui.Tester) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	m := sample.New(false)
	m.SetSecretary(true)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	tt := ui.NewTester(a.View, 1440, 1300)
	for range 4 {
		tt.Frame()
	}
	if w := a.Workspace(); w.Secretary == nil || !w.Secretary.Enabled || w.Secretary.Session == "" {
		t.Fatalf("no Secretary session: %+v", w.Secretary)
	}
	return a, m, tt
}

func userItems(t *testing.T, m *sample.Mock, session string) []client.Item {
	t.Helper()
	d, err := m.Session(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
	var out []client.Item
	for _, it := range d.Items {
		if it.Kind == "user" {
			out = append(out, it)
		}
	}
	return out
}

// Sending from the Secretary widget stays on the Overview: the message
// reaches its conversation, the line empties, and what it says shows in
// the widget.
func TestBotWidgetSendStaysOnHome(t *testing.T) {
	a, m, tt := botOnHome(t)
	session := a.Workspace().Secretary.Session
	before := len(userItems(t, m, session))
	homeState(a).comp.Text = "what is blocked today"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Frame()
	}
	if p := a.Router.Path(); p != "/home" {
		t.Fatalf("went to %q, want to stay on /home", p)
	}
	us := userItems(t, m, session)
	if len(us) != before+1 || us[len(us)-1].Text != "what is blocked today" {
		t.Fatalf("user messages %d → %d: %+v", before, len(us), us)
	}
	if homeState(a).comp.Text != "" {
		t.Fatalf("the line kept %q", homeState(a).comp.Text)
	}
	if !tt.HasText("what is blocked today") {
		t.Errorf("the widget does not show what was said: %q", tt.Texts())
	}
}

// An image attached to the line goes with the message.
func TestBotWidgetAttachedImageSent(t *testing.T) {
	a, m, tt := botOnHome(t)
	session := a.Workspace().Secretary.Session
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	st := homeState(a)
	st.comp.Ats.Add(nui.NewAttachment("pasted.png", buf.Bytes()))
	if len(st.comp.Ats.List) != 1 || !st.comp.Ats.List[0].Image() {
		t.Fatalf("not attached as an image: %+v", st.comp.Ats.List)
	}
	st.comp.Text = "look at this"
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Frame()
	}
	if p := a.Router.Path(); p != "/home" {
		t.Fatalf("went to %q", p)
	}
	us := userItems(t, m, session)
	if len(us) == 0 || !strings.Contains(us[len(us)-1].Text, "look at this") || len(us[len(us)-1].Images) != 1 {
		t.Fatalf("the image did not go with the message: %+v", us)
	}
	if len(st.comp.Ats.List) != 0 {
		t.Fatalf("the attachment stayed: %+v", st.comp.Ats.List)
	}
}

// The line to the Bot shows only while it is on; off, the widget says
// what turning it on means. New is the Overview's own button either way
// (0.0.23, E4), never in the widget.
func TestBotWidgetComposerOnlyWhenOn(t *testing.T) {
	for _, on := range []bool{false, true} {
		nui.SetLang("en")
		client.SetLanguage("en", true)
		nui.SyncReads = true
		m := sample.New(false)
		m.SetSecretary(on)
		b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/home", Sync: true})
		tt := ui.NewTester(a.View, 1440, 1300)
		for range 4 {
			tt.Frame()
		}
		has := tt.HasText("Say something, or assign a task…")
		says := tt.HasText("It watches every team once it is on; it uses quota only then.")
		if has != on || says == on {
			t.Errorf("Secretary on=%v: line shown %v, explanation shown %v", on, has, says)
		}
		if tt.HasText("New project") || !tt.HasText("New") {
			t.Errorf("Secretary on=%v: New project in the widget, or no New in the head: %q", on, tt.Texts())
		}
		a.Close()
		b.Close()
	}
}
