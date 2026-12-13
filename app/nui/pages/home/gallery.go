package home

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/grid"
)

// The add-widget gallery (SPEC §2): the kinds on the left, the chosen
// one's preview and its sizes on the right; a dialog on a computer, a
// sheet from the bottom on a phone. The widget goes into the first place
// it fits.

// galleryState is the gallery's choice while it is open.
type galleryState struct {
	open bool
	kind string
	size [2]int
}

// previewCell is a column's width the preview draws at (the prototype's
// 178, a 1440 window's), before it is scaled to fit.
const previewCell = 178

func gallery(c *ui.Context, p *nui.Page, w *client.Workspace) {
	st := &homeState(p.App).gallery
	if !st.open {
		return
	}
	kinds := nui.WidgetKinds()
	if len(kinds) == 0 {
		st.open = false
		return
	}
	if _, ok := nui.WidgetKindOf(st.kind); !ok {
		st.kind, st.size = kinds[0].Kind, [2]int{}
	}
	kind, _ := nui.WidgetKindOf(st.kind)
	cols := colsOf(p.Phone)
	sizes := slices.DeleteFunc(slices.Clone(kind.SizesOr()), func(s [2]int) bool { return s[0] > cols })
	if len(sizes) == 0 {
		sizes = [][2]int{{1, 1}}
	}
	if !slices.Contains(sizes, st.size) {
		st.size = sizes[min(2, len(sizes)-1)]
	}
	body := func() {
		if p.Phone {
			galleryList(c, st, kinds, true)
			galleryPreview(c, p, w, kind, st.size, 300, 250)
			gallerySizes(c, st, sizes)
			return
		}
		ui.Row(c).Gap(16).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(190).Shrink(0).Gap(2).Children(func() { galleryList(c, st, kinds, false) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).AlignSelf(ui.Stretch).Children(func() {
					ui.Text(c, kind.Name()).FontSize(nui.FSH2 + 2).Bold().TextColor(nui.Tok(c).Text)
				})
				galleryPreview(c, p, w, kind, st.size, 520, 330)
				gallerySizes(c, st, sizes)
			})
		})
	}
	foot := func() {
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			st.open = false
		}
		if nui.Btn(c, nui.T("Add to Overview"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
			addWidget(p, kind.Kind, st.size)
			st.open = false
			p.App.Toast(nui.T("Added: {0}", kind.Name()))
		}
	}
	if p.Phone {
		kit.Sheet(c, &st.open, nui.T("Add widget"), body, foot)
	} else {
		nui.Modal(c, &st.open, nui.T("Add widget"), 800, body, foot)
	}
}

// galleryList lists the kinds; on a phone as a row that scrolls across.
func galleryList(c *ui.Context, st *galleryState, kinds []nui.WidgetKind, phone bool) {
	k := nui.Tok(c)
	item := func(kind nui.WidgetKind) {
		b := ui.ButtonBase(c.Key(kind.Kind)).Height(32).Padding(0, 8).Gap(8).Radius(nui.RBtn).AlignItems(ui.Center).Row().Label(kind.Name())
		if kind.Kind == st.kind {
			b.Background(k.AccentSoft)
		} else if b.Hovered() {
			b.Background(k.Hover)
		}
		if b.Clicked() {
			st.kind, st.size = kind.Kind, [2]int{}
		}
		b.Children(func() {
			kit.WidgetTile(c, kind.Icon, kind.Color, 20)
			ui.Text(c, kind.Name()).FontSize(nui.FSSm).TextColor(k.Text).SingleLine()
		})
	}
	if phone {
		nui.Scroll(c).ScrollbarAxes(true, false).Shrink(0).Children(func() {
			ui.Row(c).Gap(4).Children(func() {
				for _, kind := range kinds {
					item(kind)
				}
			})
		})
		return
	}
	for _, kind := range kinds {
		item(kind)
	}
}

// galleryPreview draws the widget at a size, scaled into maxW×maxH.
func galleryPreview(c *ui.Context, p *nui.Page, w *client.Workspace, kind nui.WidgetKind, size [2]int, maxW, maxH float32) {
	pw := float32(size[0])*previewCell + float32(size[0]-1)*gap
	ph := float32(size[1])*rowH + float32(size[1]-1)*gap
	scale := min(1, maxW/pw, maxH/ph)
	frame := ui.Box(c.Key("preview")).Size(pw*scale, ph*scale).Shrink(0).AlignSelf(ui.Center).Margin(8, 0)
	frame.Children(func() {
		card := kit.WidgetCard(c).Size(pw, ph).TransformOrigin(0, 0).Scale(scale, scale).Disabled(true).DimDisabled(false)
		card.Children(func() {
			kit.WidgetHead(c, kind.Icon, kind.Color, kind.Name(), countOf(kind, w), size[0] > 1, extraOf(c, p, w, kind, size[0], size[1]))
			ui.Column(c).Gap(6).Grow(1).MinHeight(0).MinWidth(0).Children(func() { kind.Draw(c, p, w, size[0], size[1]) })
		})
	})
}

// gallerySizes is the choice of size (1×1, 2×1, 2×2, 4×2, 4×4).
func gallerySizes(c *ui.Context, st *galleryState, sizes [][2]int) {
	v := fmt.Sprint(st.size[0], "x", st.size[1])
	var opts []nui.Option
	for _, s := range sizes {
		opts = append(opts, nui.Option{Value: fmt.Sprint(s[0], "x", s[1]), Label: sizeLabel(s[0], s[1])})
	}
	if kit.Segmented(c.Key("sizes"), &v, opts).Changed() {
		for _, s := range sizes {
			if fmt.Sprint(s[0], "x", s[1]) == v {
				st.size = s
			}
		}
	}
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

func countOf(kind nui.WidgetKind, w *client.Workspace) int {
	if kind.Count == nil {
		return 0
	}
	return kind.Count(w)
}

func extraOf(c *ui.Context, p *nui.Page, w *client.Workspace, kind nui.WidgetKind, ww, hh int) func() {
	if kind.Extra == nil {
		return nil
	}
	return func() { kind.Extra(c, p, w, ww, hh) }
}
