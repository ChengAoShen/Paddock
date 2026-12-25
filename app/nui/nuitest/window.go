package nuitest

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// App is an App over src in a language ("en", "zh"), opened at start,
// reading at once (nui.Options.Sync).
func App(t testing.TB, src client.Source, lang, start string, p ...nui.Platform) (*nui.App, *nui.SourceBackend) {
	t.Helper()
	plat := nui.Platform{Sample: true, ShellVersion: "test"}
	if len(p) > 0 {
		plat = p[0]
	}
	SetLang(t, lang)
	b := nui.NewSourceBackend(src, plat)
	if lang == "zh" {
		if _, err := b.SaveSettings(func() nui.Settings { s := b.Settings(); s.Language = lang; return s }()); err != nil {
			t.Fatal(err)
		}
	}
	a := nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

// SetLang sets the views' language for a test, English after it.
func SetLang(t testing.TB, lang string) {
	nui.SetLang(lang)
	client.SetLanguage(lang, lang == "en")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
}

// Window shows view w by h, settled. As the test ends it checks that the
// view is sound (Sound).
func Window(t testing.TB, view func(), w, h float32, o ...ui.TesterOptions) *ui.Tester {
	t.Helper()
	var opts ui.TesterOptions
	if len(o) > 0 {
		opts = o[0]
	}
	tt := ui.NewTesterWith(view, w, h, opts)
	t.Cleanup(func() {
		Sound(t, tt)
		tt.Close()
	})
	Settle(tt)
	return tt
}

// Settle runs a few frames: what an action changed shows.
func Settle(tt *ui.Tester) {
	for range 4 {
		tt.Frame()
	}
}

// Sound fails t when something in tt read a signal once, wrote one while
// it was made, follows nothing, or outlived its component.
func Sound(t testing.TB, tt *ui.Tester) {
	t.Helper()
	for what, at := range map[string][]string{"read once": tt.Untracked(), "written while made": tt.OwnedWrites(), "effects that follow nothing": tt.StaticEffects()} {
		if len(at) > 0 {
			t.Errorf("%s: %q", what, at)
		}
	}
	if m := tt.DisposedMemos(); len(m) > 0 {
		t.Errorf("memos used after they went: %v", m)
	}
}

// Click clicks what (a label or text) and settles.
func Click(t testing.TB, tt *ui.Tester, what ...string) {
	t.Helper()
	for _, s := range what {
		if err := tt.Click(s); err != nil {
			t.Fatalf("%v in %q", err, tt.Texts())
		}
		Settle(tt)
	}
}

// Want fails t for each text not shown.
func Want(t testing.TB, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
}

// Gone fails t for each text still shown.
func Gone(t testing.TB, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if tt.HasText(s) {
			t.Errorf("%q still shows", s)
		}
	}
}

// TipBeside points at text and fails t unless its hover tip shows right by
// it: a tip hung on a whole row or head shows far from the pointer.
func TipBeside(t testing.TB, tt *ui.Tester, text, tip string) {
	t.Helper()
	at, ok := tt.Find(text)
	if !ok {
		t.Fatalf("no %q in %q", text, tt.Texts())
	}
	TipBesideRect(t, tt, at, tip)
}

// TipBesideRect is TipBeside for what is at a place.
func TipBesideRect(t testing.TB, tt *ui.Tester, at ui.Rect, tip string) {
	t.Helper()
	tt.MoveTo(ui.Point{X: at.X + min(at.W/2, 10), Y: at.Y + at.H/2})
	tt.Advance(2 * time.Second)
	Settle(tt)
	for _, x := range tt.AccessAll() {
		if x.Role != ui.RoleTooltip {
			continue
		}
		r := x.Bounds
		if x.Name != tip {
			t.Errorf("the tip says %q", x.Name)
		}
		if r.X > at.X+at.W || r.X+r.W < at.X || r.Y > at.Y+at.H+16 || r.Y+r.H < at.Y-16 {
			t.Errorf("the tip is at %v, what it is of at %v", r, at)
		}
		return
	}
	t.Errorf("no tip at %v", at)
}

// Shot saves tt's picture at twice the size as dir/name.png, for a person
// to look at; it does nothing without dir.
func Shot(t testing.TB, tt *ui.Tester, dir, name string) {
	t.Helper()
	if dir == "" {
		return
	}
	tt.SetScale(2)
	tt.Frame()
	SavePNG(t, dir+"/"+name+".png", tt.Image())
	tt.SetScale(1)
	tt.Frame()
}
