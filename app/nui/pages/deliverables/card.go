package deliverables

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/deliverview"
	"paddock/app/nui/kit"
)

// kindIcon is a kind's icon on its card (session.tsx kindIcon).
var kindIcon = map[string]string{"image": "image", "pdf": "doc", "markdown": "doc", "code": "code", "diff": "code", "html": "globe", "url": "globe"}

// kindLabel is a deliverable's word on its card.
func kindLabel(d client.Deliverable) string {
	switch d.Kind {
	case "image":
		return nui.T("Image")
	case "pdf":
		return "PDF"
	case "html":
		return nui.T("Web page")
	case "markdown":
		return nui.T("Document")
	case "diff":
		return nui.T("Changes")
	case "url":
		return nui.T("Link")
	}
	switch client.DeliverableType(d) {
	case "doc":
		return nui.T("Document")
	case "data":
		return nui.T("Data")
	case "code":
		return nui.T("Code")
	}
	return nui.T("File")
}

func (p *page) cards() {
	ids := func() []string {
		var out []string
		for _, d := range p.items.Get() {
			out = append(out, d.ID)
		}
		return out
	}
	ui.For(ids, func(id string) string { return id }, p.card)
}

// card is one deliverable: its thumbnail, title and ⋯, who made it for
// which task, what it is and how old.
func (p *page) card(id string) {
	k := nui.Tok()
	var last client.Deliverable // as it was, once it leaves the list
	d := nui.PickList(p.Page, func(w *client.Workspace) client.Deliverable {
		if i := slices.IndexFunc(w.Deliverables, func(d client.Deliverable) bool { return d.ID == id }); i >= 0 {
			last = w.Deliverables[i]
		}
		return last
	})
	title := func() string { return deliverview.Title(d.Get()) }
	small := s.Of(s.FontSize(nui.FSXs), s.SingleLine(true))
	menu := func(m *nui.Menu) { deliverview.Menu(p.Page, d.Peek())(m) }
	b := kit.CardButton().Style(s.Padding(0), s.Gap(0), s.Height(206), s.MinWidth(0), s.Hover(s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: k.GlassShadow}))).Label(title).
		OnClick(func() { deliverview.Open(p.Page, d.Peek(), p.Rest != "") })
	if id == p.Rest {
		b.Style(s.BorderColor(k.Accent), s.Shadow(s.BoxShadow{Spread: 1, Color: k.Accent}), s.Hover(s.BorderColor(k.Accent), s.Shadow(s.BoxShadow{Spread: 1, Color: k.Accent})))
	}
	nui.ContextMenu(b, menu) // right-click: the "⋯" menu
	b.Children(func() {
		ui.Box().Style(s.Height(128), s.NoShrink(true), s.Background(k.Well), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.Hairline)).Children(func() {
			ui.DynamicOn(func() [3]any { x := d.Get(); return [3]any{x.Kind, x.Version, client.DeliverableType(x)} }, func([3]any) { p.thumb(d.Peek()) })
		})
		ui.Column().Style(s.Padding(7, 6, 9, 11), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Tooltip(title)
				nui.MenuButton(nui.IconBtn("more", nui.T("More"), 15).Style(s.Width(22), s.Height(22), s.Radius(nui.RBtn-2)), menu, nui.MenuEnd)
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 5, 0, 0)).Children(func() {
				ui.DynamicOn(func() [2]string { x := d.Get(); return [2]string{x.Icon, x.Agent} }, func(who [2]string) { nui.Logo(who[0], who[1], 12) })
				task := nui.Pick(p.Page, func(w *client.Workspace) string {
					for _, t := range w.Tasks {
						if t.ID == d.Get().TaskID {
							return t.Title
						}
					}
					return ""
				})
				nui.Faint(func() string { return d.Get().Agent + " · " + task.Get() }).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				deliverview.EventTag(p.Page, func() string { return d.Get().EventID })
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(0, 5, 0, 0)).Children(func() {
				ui.Show(func() bool { return d.Get().Missing }, func() {
					ui.Text(nui.T("File gone")).Style(small, s.TextColor(k.OrangeFG)).Tooltip(nui.T("The original file is gone; this is the saved copy."))
				}, func() {
					ui.Text(func() string { return kindLabel(d.Get()) }).Style(small, s.TextColor(k.Text3))
				})
				nui.ShownLine(func() string {
					if n := d.Get().Version; n > 1 {
						return nui.T("{0} versions", n)
					}
					return ""
				}, nil, small, s.TextColor(k.Text3))
				ui.Spacer()
				ui.Text(p.AgoText(d.Peek().Created)).Style(small, s.TextColor(k.Text3), s.NoShrink(true))
			})
		})
	})
}

// thumb is the card's picture: an image itself, else its kind's icon.
func (p *page) thumb(d client.Deliverable) {
	icon := kindIcon[d.Kind]
	switch client.DeliverableType(d) {
	case "data":
		icon = "square.grid.2x2"
	case "doc":
		icon = "doc"
	}
	if icon == "" || nui.Glyph(icon, "") == nil {
		icon = "doc"
	}
	glyph := func() { nui.Icon(icon, 34).Style(s.TextColor(nui.Tok().Text3)) }
	if d.Kind != "image" {
		glyph()
		return
	}
	img := deliverview.Thumb(p.Page, d, deliverview.CardSide)
	ui.Show(func() bool { v := img.Get(); return v.Ready && v.Err == nil && v.Value != nil }, func() {
		ui.Image(img.Value).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
	}, glyph)
}
