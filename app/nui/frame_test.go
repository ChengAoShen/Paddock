package nui_test

import (
	"context"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func TestFrameShowsTheWorkspace(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := window(t, a, 1440, 900)
	for _, s := range []string{"Team board", "All conversations", "Projects", "Sample workspace", "Search", "Settings", "page settings"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	// The sidebar goes to pages, and Back returns.
	click(t, tt, "Extensions")
	if got := a.Router.Path(); got != "/library" || !tt.HasText("page library") {
		t.Errorf("path %q after clicking Extensions", got)
	}
	click(t, tt, "Back (⌘[)")
	if !tt.HasText("page settings") || tt.HasText("page library") {
		t.Errorf("back did not return to Settings: %q", tt.Texts())
	}
}

// The appearance and the accent follow the settings at once, making
// nothing anew; another language makes the views anew in it, with the page
// where it was scrolled.
func TestSettingsChangeTheLook(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := window(t, a, 1440, 900)
	at := func(what string) ui.Rect {
		r, ok := tt.Find(what)
		if !ok {
			t.Fatalf("no %q: %q", what, tt.Texts())
		}
		return r
	}
	entry, _ := tt.AccessByRole(ui.RoleButton, "Settings")
	set := entry.Bounds
	look := func() [2]any {
		img := tt.Image()
		return [2]any{img.At(700, 500), img.At(int(set.X)+4, int(set.Y+set.H/2))}
	}
	light, made := look(), tt.Stats().Made
	a.SaveSettings(func(s *nui.Settings) { s.Theme = "dark" })
	tt.Frame()
	dark := look()
	if dark == light {
		t.Error("Dark did not change the window")
	}
	a.SaveSettings(func(s *nui.Settings) { s.Accent = "#30a46c" })
	tt.Frame()
	if got := look(); got[1] == dark[1] {
		t.Error("the accent did not change the selected entry")
	}
	if n := tt.Stats().Made - made; n > 0 {
		t.Errorf("a change of look made %d nodes anew", n)
	}
	line := at("line 20")
	tt.Scroll(ui.Point{X: 700, Y: 500}, 0, 200)
	if got := at("line 20").Y; got != line.Y-200 {
		t.Fatalf("scrolled to %v from %v", got, line.Y)
	}
	a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
	frames(tt, 2)
	if !tt.HasText("团队看板") || tt.HasText("Team board") {
		t.Errorf("not in Chinese: %q", tt.Texts())
	}
	if got := at("line 20").Y; got != line.Y-200 {
		t.Errorf("another language scrolled the page to %v, want %v", got, line.Y-200)
	}
	a.SaveSettings(func(s *nui.Settings) { s.Language = "en" })
	frames(tt, 2)
	if !tt.HasText("Team board") {
		t.Errorf("not back in English: %q", tt.Texts())
	}
}

// changing is the sample whose workspace is another one on every read: a
// new pointer, an agent's time moved, the Hub's name counted up.
type changing struct {
	*sample.Mock
	reads int
	named bool
}

func (c *changing) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := c.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	c.reads++
	n := *w
	n.Agents = append([]client.Agent(nil), w.Agents...)
	n.Agents[0].Updated = n.Agents[0].Updated.Add(time.Duration(c.reads) * time.Second)
	if c.named {
		n.Hub.Name = strings.Repeat("I", c.reads)
	}
	return &n, err
}

func changingApp(t *testing.T, start string) (*nui.App, *changing) {
	t.Helper()
	nui.SetLang("en")
	client.SetLanguage("en", true)
	src := &changing{Mock: sample.New(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true})
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, src
}

// The workspace read again leaves what the person is at alone: where the
// page and the tree are scrolled, the field with the keyboard and what is
// typed in it, an open menu; and it makes nothing anew.
func TestRefreshKeepsTheirPlace(t *testing.T) {
	a, src := changingApp(t, "/settings")
	tt := window(t, a, 1440, 900)
	click(t, tt, "note")
	tt.Type("half a wo")
	tt.Scroll(ui.Point{X: 700, Y: 500}, 0, 40)
	tt.Scroll(ui.Point{X: 100, Y: 700}, 0, 60)
	place := func() [2]ui.Rect {
		line, ok := tt.Find("line 10")
		row, ok2 := tt.Find("Backend")
		if !ok || !ok2 {
			t.Fatalf("lost: %q", tt.Texts())
		}
		return [2]ui.Rect{line, row}
	}
	before, made := place(), tt.Stats().Made
	src.named = true
	for range 5 {
		a.Refresh()
		tt.Frame()
	}
	if got := place(); got != before {
		t.Errorf("scrolled from %v to %v", before, got)
	}
	if !tt.HasText("hub " + strings.Repeat("I", src.reads)) {
		t.Errorf("the page did not follow the workspace: %q", tt.Texts()[:6])
	}
	if n := tt.Stats().Made - made; n > 0 {
		t.Errorf("5 refreshes made %d nodes anew", n)
	}
	tt.Type("rd") // still has the keyboard, the caret at its end
	if !tt.HasText("half a word") || !tt.Focused("note") {
		t.Errorf("the field lost what was typed or the focus: %q", tt.Texts()[:6])
	}
	if err := tt.RightClick("Backend"); err != nil {
		t.Fatal(err)
	}
	a.Refresh()
	frames(tt, 2)
	if !tt.HasText("Rename…") {
		t.Error("a refresh closed the menu")
	}
}

// A window nobody touches draws nothing, but for a working agent's ring,
// and a workspace read again that shows nothing new draws nothing either.
func TestIdleWindowDrawsNothing(t *testing.T) {
	a, _ := changingApp(t, "/settings")
	tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{ReduceMotion: true}) // the rings stand still
	t.Cleanup(tt.Close)
	settle(tt)
	before := tt.Stats()
	tt.Advance(10 * time.Second)
	if n := tt.Stats().Frames - before.Frames; n > 0 || tt.FrameRequested() {
		t.Errorf("idle, the window drew %d frames in 10 s", n)
	}
	for range 5 {
		a.Refresh()
		tt.Frame()
	}
	if n := tt.Stats().Painted - before.Painted; n > 0 {
		t.Errorf("5 refreshes with nothing new painted %d nodes", n)
	}
	// With motion, a ring steps pulseFPS times a second and repaints itself
	// alone.
	moving := window(t, a, 1440, 900)
	settle(moving)
	b := moving.Stats()
	moving.Advance(time.Second)
	n := moving.Stats()
	if f := n.Frames - b.Frames; f > 14 || n.Made != b.Made || n.Arranged != b.Arranged {
		t.Errorf("a working ring: %d frames a second, %d made, %d arranged", f, n.Made-b.Made, n.Arranged-b.Arranged)
	}
}

// A page the router keeps hidden stands still while the workspace moves,
// and is up to date as it shows again.
func TestHiddenPageStandsStill(t *testing.T) {
	a, src := changingApp(t, "/settings")
	tt := window(t, a, 1440, 900)
	a.Go("/quotas")
	tt.Frame()
	src.named = true
	a.Refresh()
	tt.Frame()
	a.Router.Back()
	tt.Frame()
	if want := "hub " + strings.Repeat("I", src.reads); !tt.HasText(want) {
		t.Errorf("shown again, the page is behind: want %q in %q", want, tt.Texts()[:6])
	}
}

// A toast goes by itself, its button acts once and closes it, and the next
// one takes its place for its own time.
func TestToasts(t *testing.T) {
	a, _ := newApp(t, "/settings")
	tt := window(t, a, 1440, 900)
	a.Toast("First")
	tt.Frame()
	tt.Advance(3 * time.Second)
	opened := 0
	a.ToastAction("Second", "Open", func() { opened++ })
	tt.Frame()
	tt.Advance(3 * time.Second) // the first one's time is over
	if tt.HasText("First") || !tt.HasText("Second") {
		t.Fatalf("texts %q", tt.Texts())
	}
	click(t, tt, "Open")
	if opened != 1 || a.Toasting() || tt.HasText("Second") {
		t.Fatalf("opened %d, still toasting %v", opened, a.Toasting())
	}
	a.Toast("Third")
	tt.Frame()
	tt.Advance(6 * time.Second)
	if tt.HasText("Third") || a.Toasting() {
		t.Fatal("the toast stayed")
	}
}

// The zone picker's list is cut as one types, and a choice is told.
func TestZonePickerSearch(t *testing.T) {
	nui.SetLang("en")
	zone := ui.NewSignal("America/Chicago")
	tt := tester(t, func() {
		ui.Column().Style(s.Padding(20), s.Align(s.Start)).Children(func() {
			nui.ZonePicker(zone, nui.AllZoneOptions(zone.Peek()), 220, nil)
		})
	}, 600, 500)
	click(t, tt, "Chicago time")
	if !tt.HasText("New York time") {
		t.Fatalf("no list: %q", tt.Texts())
	}
	tt.Type("+9")
	tt.Frame()
	if !tt.HasText("Tokyo time") || tt.HasText("Paris time") {
		t.Errorf("+9 did not narrow the list: %q", tt.Texts())
	}
	click(t, tt, "Tokyo time")
	if zone.Peek() != "Asia/Tokyo" || tt.HasText("New York time") {
		t.Fatalf("zone %q, texts %q", zone.Peek(), tt.Texts())
	}
}

func TestNavRemembersRail(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	src := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	defer src.Close()
	b := &memState{SourceBackend: src}
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	a.ToggleNav()
	tt.Frame()
	if !strings.Contains(string(b.LoadUIState()), `"rail":true`) {
		t.Fatalf("rail not saved: %s", b.LoadUIState())
	}
	a.Close()
	// A new App over the same state starts on the rail.
	a2 := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	defer a2.Close()
	tt2 := tester(t, a2.View, 1440, 900)
	tt2.Frame()
	if !tt2.HasText("Show sidebar") {
		t.Errorf("the sidebar is not on the rail: %q", tt2.Texts())
	}
}

// TestEnglishRoleNames: the sample's role names follow the views'
// language, also after it changes.
func TestEnglishRoleNames(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("zh", false)
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	defer a.Close()
	if client.Lang() != "en" || !client.EnglishRolesOn() {
		t.Errorf("client language %q, English roles %v in an English UI", client.Lang(), client.EnglishRolesOn())
	}
}

// A tree row's menu opens its dialogs, and a rename reaches the source.
func TestTreeRowMenuRenames(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	tt := tester(t, a.View, 1440, 900)
	tt.Frame()
	choose(t, tt, "Explore", "Rename…")
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("ZZ")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	found := false
	for _, ag := range a.Workspace().Agents {
		if strings.Contains(ag.Name, "ZZ") {
			found = true
		}
	}
	if !found {
		t.Errorf("no agent renamed: %q", tt.Texts())
	}
}

// handedOffApp is the sample with one conversation handed to another
// program.
func handedOffApp(t *testing.T, start string) (a *nui.App, m *sample.Mock, nid string) {
	t.Helper()
	nui.SetLang("en")
	m = sample.New(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a = nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	nid, err := m.Handoff(context.Background(), "a-docs", client.HandoffInput{Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	return a, m, nid
}

func TestT(t *testing.T) {
	nui.SetLang("zh")
	defer nui.SetLang("en")
	if got := nui.T("Settings"); got != "设置" {
		t.Errorf("T(Settings) = %q", got)
	}
	if got := nui.T("Works once, expires {0}", "15:04"); got != "只能用一次，15:04 过期" {
		t.Errorf("T with an argument = %q", got)
	}
	if got := nui.T("A string nobody translated"); got != "A string nobody translated" {
		t.Errorf("untranslated = %q", got)
	}
	if got := nui.AgentdText("the zip is larger than 50 MiB"); got != "zip 大于 50 MiB" {
		t.Errorf("agentd pattern = %q", got)
	}
}
