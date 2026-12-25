package deliverables

import (
	"net/url"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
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
		Icon: "photo_library", Color: s.Hex("#ff9f0a"), Page: "/deliverables",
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
func ovTint(d client.Deliverable) s.Color {
	k := nui.Tok()
	switch client.DeliverableType(d) {
	case "image":
		return k.Orange.Alpha(.14)
	case "code":
		return k.Accent.Alpha(.10)
	case "web":
		return k.Green.Alpha(.12)
	case "data":
		return s.Hex("#af52de").Alpha(.12)
	}
	return k.Well
}

func ovDelivWidget(p *nui.Page, _ *client.Workspace, ww, hh int) {
	k := nui.Tok()
	items := nui.PickList(p, ovLatest)
	if ww == 1 && hh == 1 {
		kit.Stat(func() string { return strconv.Itoa(len(items.Get())) }, s.Color{}, func() string { return nui.T("Deliverables") })
		return
	}
	ov := deliverview.OverviewViewer(p.App)
	kit.ImageViewer(p, ov, func() []kit.ViewerItem { return deliverview.ImageSet(p, p.Workspace(), items.Get()) }, kit.ViewerOpts{Load: deliverview.ImageLoader(p)})
	open := func(d client.Deliverable) {
		if d.Kind == "image" {
			ov.Show("dlv:" + d.ID) // over the widget's images (SPEC §11.1)
			return
		}
		p.Go("/deliverables/" + url.PathEscape(d.ID))
	}
	ui.Show(func() bool { return len(items.Get()) == 0 }, func() { kit.WidgetEmpty(p.Phone, nui.T("No deliverables yet")) }, func() {
		if hh == 1 {
			first := func() client.Deliverable {
				if l := items.Get(); len(l) > 0 {
					return l[0]
				}
				return client.Deliverable{}
			}
			kit.Row().Children(func() {
				kit.Muted(func() string { return first().Title }).Style(s.Grow(1))
				nui.Btn(nui.T("Open"), "", nui.BtnDefault, nui.BtnXs).OnClick(func() { open(first()) })
			})
			return
		}
		across := 2
		if ww >= 4 {
			across = 4
		}
		type tile struct{ id, title, agent, kind string }
		tiles := func() []tile {
			out := make([]tile, across) // the places left over are empty
			for i, d := range items.Get() {
				if i < across {
					out[i] = tile{d.ID, d.Title, d.Agent, client.DeliverableType(d)}
				} else {
					break
				}
			}
			return out
		}
		ui.Row().Style(s.Gap(8), s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
			for i := range across {
				ui.DynamicOn(func() tile { return tiles()[i] }, func(x tile) {
					if x.id == "" {
						ui.Box().Style(s.Grow(1), s.Width(0))
						return
					}
					d := ui.Untrack(items.Get)[i]
					kit.Thumb(ovTint(d)).Style(s.Grow(1), s.Width(0)).Label(x.title).OnClick(func() { open(d) }).Children(func() {
						ui.Text(x.title).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.MinWidth(0))
						kit.Faint(x.agent)
					})
				})
			}
		})
	})
}
