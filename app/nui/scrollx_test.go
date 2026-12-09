package nui_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/nui"
)

var (
	sidewaysMD   markdown.Options
	sidewaysCode = "x := " + strings.Repeat("wide ", 80) + "// end"
)

func init() {
	nui.SidewaysCode(&sidewaysMD)
	nui.Register(nui.PageDef{Head: "sideways-test", Title: "Settings", View: func(c *ui.Context, p *nui.Page) {
		ui.Text(c, "Plain text that fits").Wrap()
		markdown.View(c, "Some words.\n\n```go\n"+sidewaysCode+"\n```\n", &sidewaysMD)
	}})
}

// A sideways scroll over a wide code block moves it; over plain text it
// does nothing, and the window keeps it from going back.
func TestSidewaysScrollsCode(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/settings")
	a.Go("/sideways-test")
	tt := ui.NewTester(a.View, 1000, 700)
	for range 4 {
		tt.Frame()
	}
	// The code's line, as much of it as shows: scrolled, it starts at the
	// block's edge, left of where the text began.
	codeAt := func() ui.Rect {
		r, ok := tt.Find(sidewaysCode + "\n")
		if !ok {
			r, ok = tt.Find(sidewaysCode)
		}
		if !ok {
			t.Fatalf("no code block: %q", tt.Texts())
		}
		return r
	}
	code := codeAt()
	plain, _ := tt.Find("Plain text that fits")
	tt.Scroll(plain.X+20, plain.Y+plain.H/2, 300, 0)
	tt.Frame()
	if got := a.Router.Path(); got != "/sideways-test" {
		t.Fatalf("a sideways scroll over text went to %s", got)
	}
	if got := codeAt(); got != code {
		t.Fatalf("a sideways scroll over text moved the code block: %v (was %v)", got, code)
	}
	tt.Scroll(code.X+40, code.Y+code.H/2, 300, 0)
	for range 2 {
		tt.Frame()
	}
	if moved := codeAt(); moved.X >= code.X {
		t.Fatalf("the code block stayed at %v (was %v)", moved, code)
	}
	if got := a.Router.Path(); got != "/sideways-test" {
		t.Fatalf("a sideways scroll over code went to %s", got)
	}
}

// A row inside a row that scrolls sideways scrolls first; at its end the
// scroll goes on to the outer row.
func TestSidewaysPassesOnAtTheEnd(t *testing.T) {
	var outer, inner ui.ScrollState
	tt := ui.NewTester(func(c *ui.Context) {
		nui.ScrollX(c, &outer).Width(400).Children(func() {
			ui.Row(c).Shrink(0).Width(900).Children(func() {
				nui.ScrollX(c, &inner).Width(300).Shrink(0).Children(func() {
					ui.Box(c).Size(600, 40).Shrink(0)
				})
			})
		})
	}, 600, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Scroll(100, 20, 200, 0)
	tt.Frame()
	if inner.X != 200 || outer.X != 0 {
		t.Fatalf("first scroll: inner %v, outer %v; want 200, 0", inner.X, outer.X)
	}
	tt.Scroll(100, 20, 200, 0)
	tt.Frame()
	if inner.X != inner.MaxX || inner.MaxX != 300 {
		t.Fatalf("inner at %v of %v, want its end, 300", inner.X, inner.MaxX)
	}
	tt.Scroll(100, 20, 200, 0)
	tt.Frame()
	if outer.X != 200 {
		t.Fatalf("at the inner row's end the outer row is at %v, want 200", outer.X)
	}
}
