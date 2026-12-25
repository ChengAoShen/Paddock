package home

import (
	"fmt"
	"slices"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/nuitest"
)

// statCase is the kind and cell width the stat test page draws at 1×1.
type statCase struct {
	kind  string
	cellW float32
}

var (
	stat     = ui.NewSignal(statCase{})
	statBody ui.Element
)

func init() {
	nui.Register(nui.PageDef{Head: "stattest", Title: "Stat test", View: func(p *nui.Page) {
		ui.Show(func() bool { return p.Workspace() != nil }, func() {
			ui.DynamicOn(stat.Get, func(c statCase) {
				kind, ok := nui.WidgetKindOf(c.kind)
				if !ok {
					return
				}
				// The card as wide as a cell and as tall as what is in it:
				// the body takes the height its content needs, nothing grows
				// or clips.
				kit.WidgetCard().Style(s.Width(c.cellW)).Children(func() {
					kit.WidgetHead(kind.Icon, kind.Color, kind.Name(), nil, false, nil)
					ui.Column().Ref(&statBody).Style(s.Gap(6), s.MinWidth(0)).Children(func() { kind.Draw(p, ui.Untrack(p.Workspace), 1, 1) })
				})
			})
		})
	}})
}

// A 1×1 widget's content fits in its cell (kit.StatH, kit.PhoneStatH: a
// row less the card's padding and head), at a computer's cell and a phone's, in
// English and Chinese, with every kind of data.
func TestOneByOneFitsItsCell(t *testing.T) {
	for name, v := range map[string]variantSource{"bot-off": {}, "bot-on": {botOn: true}, "no-subs": {noSubs: true}, "empty": {empty: true}} {
		for _, lang := range []string{"en", "zh"} {
			v.Mock = sample.New(false)
			a, _ := nuitest.App(t, v, lang, "/stattest")
			for _, phone := range []bool{false, true} {
				view, width, cell, room := a.View, float32(1440), float32(178), float32(kit.StatH)
				if phone {
					// A 390 phone: two columns of (390 - 2×16 - 14) / 2.
					view, width, cell, room = a.PhoneView("/stattest"), 390, 165, kit.PhoneStatH
				}
				// A window of its own for each: they share stat and statBody, so
				// one closes before the next opens.
				t.Run(fmt.Sprintf("%s/%s/%v", name, lang, phone), func(t *testing.T) {
					tt := nuitest.Window(t, view, width, 900)
					for _, kind := range nui.WidgetKinds() {
						if !slices.Contains(kind.SizesOr(), [2]int{1, 1}) {
							continue
						}
						t.Run(kind.Kind, func(t *testing.T) {
							stat.Set(statCase{kind.Kind, cell})
							nuitest.Settle(tt)
							h := statBody.LayoutBounds().H
							if h == 0 {
								t.Fatalf("the body was not measured: %q", tt.Texts())
							}
							if h > room+0.5 {
								t.Errorf("1×1 content is %.1f tall, the cell has room for %v: %q", h, room, tt.Texts())
							}
						})
					}
				})
			}
		}
	}
}
