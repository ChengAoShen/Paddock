package home

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// statCase is the kind and cell width the stat test page draws at 1×1;
// statBody is the height its body took in the last frame.
var (
	statCase struct {
		kind  string
		cellW float32
	}
	statBody ui.Rect
)

func init() {
	nui.Register(nui.PageDef{Head: "stattest", Title: "Stat test", View: func(c *ui.Context, p *nui.Page) {
		w := p.Workspace()
		kind, ok := nui.WidgetKindOf(statCase.kind)
		if w == nil || !ok {
			return
		}
		// The card as wide as a cell and as tall as what is in it: the
		// body takes the height its content needs, nothing grows or clips.
		kit.WidgetCard(c).Width(statCase.cellW).Children(func() {
			kit.WidgetHead(c, kind.Icon, kind.Color, kind.Name(), countOf(kind, w), false, nil)
			body := ui.Column(c.Key("stat-body")).Gap(6).MinWidth(0)
			statBody = body.LayoutBounds()
			body.Children(func() { kind.Draw(c, p, w, 1, 1) })
		})
	}})
}

// A 1×1 widget's content fits in its cell (kit.StatH: a row less the
// card's padding and head), at a computer's cell and a phone's, in
// English and Chinese, with every kind of data.
func TestOneByOneFitsItsCell(t *testing.T) {
	t.Cleanup(func() { nui.SetLang("en") })
	variants := map[string]variantSource{
		"bot-off": {}, "bot-on": {botOn: true}, "no-subs": {noSubs: true}, "empty": {empty: true},
	}
	for name, v := range variants {
		v.Mock = sample.New(false)
		a, _ := variantApp(t, v, "/stattest")
		for _, lang := range []string{"en", "zh"} {
			nui.SetLang(lang)
			for _, phone := range []bool{false, true} {
				view, width, cell := a.View, 1440, float32(178)
				if phone {
					// A 390 phone: two columns of (390 - 2×16 - 14) / 2.
					view, width, cell = a.PhoneView("/stattest"), 390, 165
				}
				tt := ui.NewTester(view, width, 900)
				for _, kind := range nui.WidgetKinds() {
					if !slices.Contains(kind.SizesOr(), [2]int{1, 1}) {
						continue
					}
					t.Run(fmt.Sprintf("%s/%s/%v/%s", name, lang, phone, kind.Kind), func(t *testing.T) {
						statCase.kind, statCase.cellW = kind.Kind, cell
						statBody = ui.Rect{}
						for range 3 {
							tt.Frame()
						}
						if statBody.H == 0 {
							t.Fatalf("the body was not measured: %q", tt.Texts())
						}
						if statBody.H > kit.StatH+0.5 {
							t.Errorf("1×1 content is %.1f tall, the cell has room for %d: %q", statBody.H, kit.StatH, tt.Texts())
						}
					})
				}
			}
		}
	}
}
