package deliverables

import (
	"fmt"
	"net/url"
	"slices"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/deliverview"
	"paddock/app/nui/kit"
)

// The deliverables widget on the Overview (SPEC §2.1): at 1×1 how many
// there are; wider, the latest as tiles (two across, four from four
// columns); one row high, the latest with its button. A tile opens that
// deliverable.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "deliv", Name: func() string { return nui.T("Deliverables") },
		Icon: "photo_library", Color: ui.Hex("#ff9f0a"), Page: "/deliverables",
		Sizes: [][2]int{{1, 1}, {2, 1}, {2, 2}, {4, 2}},
		Draw:  ovDelivWidget,
	})
}

// ovLatest are the presented deliverables, newest first.
func ovLatest(w *client.Workspace) []client.Deliverable {
	var out []client.Deliverable
	for _, d := range w.Deliverables {
		if d.Presented && !d.Hidden {
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b client.Deliverable) int { return b.Created.Compare(a.Created) })
	return out
}

// ovTint is a tile's soft color by the deliverable's type.
func ovTint(k *nui.Tokens, d client.Deliverable) ui.Color {
	switch client.DeliverableType(d) {
	case "image":
		return k.Orange.Alpha(.14)
	case "code":
		return k.Accent.Alpha(.10)
	case "web":
		return k.Green.Alpha(.12)
	case "data":
		return ui.Hex("#af52de").Alpha(.12)
	}
	return k.Well
}

func ovDelivWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	k := nui.Tok(c)
	items := ovLatest(w)
	if ww == 1 && hh == 1 {
		kit.Stat(c, fmt.Sprint(len(items)), ui.Color{}, nui.T("Deliverables"))
		return
	}
	if len(items) == 0 {
		kit.WidgetEmpty(c, p.Phone, nui.T("No deliverables yet"))
		return
	}
	ov := deliverview.OverviewViewer(p.App)
	kit.ImageViewer(c, p, ov, deliverview.ImageSet(p, w, items), kit.ViewerOpts{Load: deliverview.ImageLoader(p, w)})
	open := func(d client.Deliverable) {
		if d.Kind == "image" {
			ov.Show("dlv:" + d.ID) // over the widget's images (SPEC §11.1)
			return
		}
		p.Go("/deliverables/" + url.PathEscape(d.ID))
	}
	if hh == 1 {
		d := items[0]
		kit.Row(c).Children(func() {
			kit.Muted(c, d.Title).Grow(1)
			if nui.Btn(c, nui.T("Open"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
				open(d)
			}
		})
		return
	}
	across := 2
	if ww >= 4 {
		across = 4
	}
	rows := 1
	if hh >= 4 {
		rows = 2
	}
	ui.Column(c).Gap(8).Grow(1).MinHeight(0).MinWidth(0).Children(func() {
		for r := range rows {
			ui.Row(c.Key(fmt.Sprint("r", r))).Gap(8).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				for i := range across {
					n := r*across + i
					if n >= len(items) {
						ui.Box(c.Key(fmt.Sprint("e", i))).Grow(1).Width(0)
						continue
					}
					d := items[n]
					t := kit.Thumb(c.Key(d.ID), ovTint(k, d)).Grow(1).Width(0).Label(d.Title)
					if t.Clicked() {
						open(d)
					}
					t.Children(func() {
						ui.Text(c, d.Title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0)
						kit.Faint(c, d.Agent)
					})
				}
			})
		}
	})
}
