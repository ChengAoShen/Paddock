package home

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"
)

// The add-widget gallery (SPEC §2): the kinds on the left, the chosen
// one's preview and its sizes on the right; a dialog on a computer, a
// sheet from the bottom on a phone. The widget goes into the first place
// it fits.

// previewCell is a column's width the preview draws at (the prototype's
// 178, a 1440 window's), before it is scaled to fit.
const previewCell = 178

// sizesOf are the sizes of kind the page's columns hold.
func sizesOf(kind nui.WidgetKind, phone bool) [][2]int {
	sizes := slices.DeleteFunc(slices.Clone(kind.SizesOr()), func(s [2]int) bool { return s[0] > colsOf(phone) })
	if len(sizes) == 0 {
		return [][2]int{{1, 1}}
	}
	return sizes
}

// choice is the gallery's: a kind at a size.
type choice struct {
	kind string
	size [2]int
}

func choose(kind nui.WidgetKind, phone bool) choice {
	sizes := sizesOf(kind, phone)
	return choice{kind.Kind, sizes[min(2, len(sizes)-1)]}
}

func (c choice) of() nui.WidgetKind { kind, _ := nui.WidgetKindOf(c.kind); return kind }

func gallery(p *nui.Page) {
	kinds := nui.WidgetKinds()
	if len(kinds) == 0 {
		return
	}
	at := ui.NewSignal(choose(kinds[0], p.Phone))
	preview := func(w, h float32) { ui.DynamicOn(at.Get, func(c choice) { galleryPreview(p, c, w, h) }) }
	body := func(func()) {
		if p.Phone {
			galleryList(at, kinds, true)
			preview(300, 250)
			gallerySizes(at, true)
			return
		}
		ui.Row().Style(style.Gap(16), style.Align(style.Stretch)).Children(func() {
			ui.Column().Style(style.Width(190), style.NoShrink(true), style.Gap(2)).Children(func() { galleryList(at, kinds, false) })
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Text(func() string { return at.Get().of().Name() }).Style(style.FontSize(nui.FSH2+2), style.FontWeight(style.Bold), style.TextColor(nui.Tok().Text), style.AlignSelf(style.Stretch))
				preview(520, 330)
				gallerySizes(at, false)
			})
		})
	}
	foot := func(done func()) {
		ui.Spacer()
		nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).OnClick(done)
		nui.Btn(nui.T("Add to Overview"), "plus", nui.BtnPrimary, nui.BtnSm).OnClick(func() {
			c := at.Peek()
			addWidget(p, c.kind, c.size)
			done()
			p.App.Toast(nui.T("Added: {0}", c.of().Name()))
		})
	}
	p.App.OpenDialog(func(open *ui.Signal[bool]) {
		if p.Phone {
			kit.Sheet(open, nui.T("Add widget"), body, foot)
		} else {
			nui.Modal(open, nui.T("Add widget"), 800, body, foot)
		}
	})
}

// galleryList lists the kinds; on a phone as a row that scrolls across.
func galleryList(at *ui.Signal[choice], kinds []nui.WidgetKind, phone bool) {
	k := nui.Tok()
	items := func() {
		for _, kind := range kinds {
			on := func() bool { return at.Get().kind == kind.Kind }
			ui.ButtonBase().Style(style.Height(32), style.Padding(0, 8), style.Gap(8), style.Radius(nui.RBtn), style.Justify(style.Start), style.NoShrink(true),
				style.Hover(style.Background(k.Hover)), style.When(on, style.Background(k.AccentSoft), style.Hover(style.Background(k.AccentSoft)))).Label(kind.Name()).Children(func() {
				kit.WidgetTile(kind.Icon, kind.Color, 20)
				ui.Text(kind.Name()).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text), style.SingleLine(true))
			}).OnClick(func() {
				if !on() {
					at.Set(choose(kind, phone))
				}
			})
		}
	}
	if phone {
		nui.ScrollX(nil).Style(style.NoShrink(true), style.Gap(4), style.Padding(0, 0, nui.ScrollGutter, 0)).Children(items)
		return
	}
	items()
}

// galleryPreview draws the widget at a size, scaled into maxW×maxH.
func galleryPreview(p *nui.Page, c choice, maxW, maxH float32) {
	pw := float32(c.size[0])*previewCell + float32(c.size[0]-1)*gap
	ph := float32(c.size[1])*rowH + float32(c.size[1]-1)*gap
	scale := min(1, maxW/pw, maxH/ph)
	ui.Box().Style(style.Width(pw*scale), style.Height(ph*scale), style.NoShrink(true), style.AlignSelf(style.Center), style.Margin(8, 0)).Children(func() {
		card := kit.WidgetCard().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Width(pw), style.Height(ph), style.Pose(style.Transform{Scale: scale, OriginX: style.Frac(0), OriginY: style.Frac(0)})).IgnoreInput(true)
		card.Children(func() { widget(p, c.of(), c.size[0], c.size[1], c.size[1]) })
	})
}

// gallerySizes is the choice of size (1×1, 2×1, 2×2, 4×2, 4×4).
func gallerySizes(at *ui.Signal[choice], phone bool) {
	name := func(s [2]int) string { return fmt.Sprint(s[0], "x", s[1]) }
	ui.DynamicOn(func() string { return at.Get().kind }, func(kind string) {
		var opts []nui.Option
		sizes := sizesOf(choice{kind: kind}.of(), phone)
		for _, s := range sizes {
			opts = append(opts, nui.Option{Value: name(s), Label: fmt.Sprintf("%d×%d", s[0], s[1])})
		}
		kit.Segmented(func() string { return name(at.Get().size) }, opts, func(v string) {
			at.Set(choice{kind, sizes[slices.IndexFunc(sizes, func(s [2]int) bool { return name(s) == v })]})
		})
	})
}

// addWidget puts a widget of kind into the page's layout, at the first
// place it fits.
func addWidget(p *nui.Page, kind string, size [2]int) {
	cols := colsOf(p.Phone)
	l := layoutOf(p.App.Settings(), p.Phone)
	x, y := grid.FirstFree(l, size[0], size[1], cols)
	l = append(l, grid.Placement{ID: newID(l, kind), Kind: kind, X: x, Y: y, W: min(size[0], cols), H: size[1]})
	save(p, grid.Compact(l))
}
