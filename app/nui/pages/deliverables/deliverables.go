// Package deliverables is the native Deliverables page (frontend/src/
// pages/deliverables.tsx): what the agents produced, a grid of cards with
// thumbnails, filtered by task, and the file viewed in place beside it in
// an inset pane: images, markdown, code, diffs, and, on the desktop, PDFs
// and HTML prototypes in a web view that reaches nothing of the app.
package deliverables

import (
	"context"
	"path"
	"sort"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "deliverables", Title: "Deliverables", OwnStage: true, View: view})
}

var (
	taskFilter = "all"
)

// kindIcon is a kind's icon on its card (session.tsx kindIcon).
var kindIcon = map[string]string{"image": "image", "pdf": "doc", "markdown": "doc", "code": "code", "diff": "code", "html": "globe", "url": "globe"}

// kindLabel is a kind's word on its card.
func kindLabel(kind string) string {
	switch kind {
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
	return nui.T("Code")
}

// title is a deliverable's title; the Hub's own English names for a tool's
// screenshot and a turn's changes are translated.
func title(d client.Deliverable) string {
	switch d.Title {
	case "Screenshot", "Changes":
		return nui.T(d.Title)
	}
	return d.Title
}

func view(c *ui.Context, p *nui.Page) {
	w := p.Workspace()
	if w == nil {
		if p.Phone {
			nui.Loading(c)
			return
		}
		nui.Panel(c).Grow(1).Children(func() { nui.Loading(c) })
		return
	}
	var sel *client.Deliverable
	for i := range w.Deliverables {
		if w.Deliverables[i].ID == p.Rest && p.Rest != "" {
			sel = &w.Deliverables[i]
		}
	}
	if p.Phone {
		if sel != nil {
			viewer(c, p, *sel, false)
			return
		}
		list(c, p, w, nil)
		return
	}
	nui.Panel(c).Grow(1).Children(func() {
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			left := ui.Column(c).MinWidth(0).MinHeight(0)
			if sel != nil {
				left.WidthPercent(42)
			} else {
				left.Grow(1)
			}
			left.Children(func() {
				ui.Column(c).Grow(1).MinHeight(0).Padding(18, 20, 0, 20).Children(func() { list(c, p, w, sel) })
			})
			if sel != nil {
				// The file in an inset pane whose corners sit inside the
				// panel's (.dsplit .dview).
				k := nui.Tok(c)
				ui.Column(c.Key("view:"+sel.ID)).Grow(1).MinWidth(0).MinHeight(0).Margin(10, 10, 10, 0).
					Radius(nui.RPanel-8).Clip().Border(1, k.Hairline).Background(k.FrostBG).Children(func() {
					viewer(c, p, *sel, true)
				})
			}
		})
	})
}

func list(c *ui.Context, p *nui.Page, w *client.Workspace, sel *client.Deliverable) {
	k := nui.Tok(c)
	items := append([]client.Deliverable(nil), w.Deliverables...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].Created.After(items[j].Created) })
	if taskFilter != "all" {
		var f []client.Deliverable
		for _, d := range items {
			if d.TaskID == taskFilter {
				f = append(f, d)
			}
		}
		items = f
	}
	if p.Phone {
		nui.PhoneTitle(c, p, nui.T("Deliverables"))
		nui.Muted(c, nui.T("Screenshots, documents and patches the agents shared")).Wrap()
	} else {
		nui.PageHead(c, nui.T("Deliverables"), nui.T("Screenshots, documents and patches the agents shared"), nil)
	}
	ui.Row(c).Gap(10).Margin(0, 0, 12, 0).Children(func() {
		opts := []nui.Option{{Value: "all", Label: nui.T("All tasks")}}
		for _, t := range w.Tasks {
			for _, d := range w.Deliverables {
				if d.TaskID == t.ID {
					opts = append(opts, nui.Option{Value: t.ID, Label: t.Title})
					break
				}
			}
		}
		nui.Dropdown(c, &taskFilter, opts, nui.DropdownOpts{Label: nui.T("Task")})
		n := nui.T("{0} items", len(items))
		if len(items) == 1 {
			n = nui.T("{0} item", len(items))
		}
		nui.Faint(c, n)
	})
	if len(items) == 0 {
		nui.Empty(c, nui.T("Nothing delivered yet"), func() {
			ui.Text(c, nui.T("Files agents share show up here and in the conversation")).
				TextColor(k.Text2).TextAlign(ui.Center).Wrap().MaxWidth(420)
		})
		return
	}
	titles := map[string]string{}
	for _, t := range w.Tasks {
		titles[t.ID] = t.Title
	}
	card := func(i int) {
		d := items[i]
		on := sel != nil && sel.ID == d.ID
		b := nui.Frost(c, ui.ButtonBase(c).Grow(1).Height(206).Radius(nui.RCard).Clip().AlignItems(ui.Stretch).Justify(ui.Start)).Label(title(d))
		b.Column()
		if on {
			b.BorderColor(k.Accent).Shadow(0, 0, 0, 1, k.Accent)
		} else if b.Hovered() {
			b.Shadow(0, 4, 16, 0, k.GlassShadow)
		}
		b.Children(func() {
			ui.Box(c).Height(128).Shrink(0).Background(k.Well).Center().Clip().BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
				thumb(c, p, d)
			})
			ui.Column(c).Padding(9, 11).Gap(4).Children(func() {
				ui.Text(c, title(d)).FontWeight(600).TextColor(k.Text).SingleLine()
				ui.Row(c).Gap(6).Children(func() {
					nui.Logo(c, d.Icon, d.Agent, 12)
					nui.Faint(c, d.Agent+" · "+titles[d.TaskID]).SingleLine().Shrink(1)
				})
				ui.Row(c).Gap(6).Children(func() {
					nui.Faint(c, kindLabel(d.Kind))
					nui.Faint(c, "v"+itoa(d.Version))
					ui.Spacer(c)
					nui.Faint(c, nui.AgoText(d.Created))
				})
			})
		})
		if b.Clicked() {
			if sel != nil {
				p.Replace("/deliverables/" + d.ID)
			} else {
				p.Go("/deliverables/" + d.ID)
			}
		}
	}
	if p.Phone {
		// Two columns in the tab's scroll.
		ui.Column(c).Gap(12).Children(func() {
			for i := 0; i < len(items); i += 2 {
				ui.Row(c.Key(items[i].ID)).Gap(12).Height(206).AlignItems(ui.Stretch).Children(func() {
					card(i)
					if i+1 < len(items) {
						card(i + 1)
					} else {
						ui.Box(c).Grow(1)
					}
				})
			}
		})
		return
	}
	// A grid whose columns share the width alike, so no row's cards differ
	// from another's by a pixel (GridView shares a row's width by its own
	// count).
	nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		nui.CardGrid(c, 210, 0, 12).Padding(2, 2, 24, 2).Children(func() {
			for i := range items {
				card(i)
			}
		})
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// file reads a deliverable's bytes.
func file(p *nui.Page, d client.Deliverable) nui.Data[fileData] {
	ref := "dlv:" + d.ID
	return nui.Load(p.App, "file:"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (fileData, error) {
		mime, b, err := s.File(ctx, ref)
		return fileData{mime: mime, data: b}, err
	})
}

type fileData struct {
	mime string
	data []byte
}

// image decodes an image deliverable, off the main thread.
func image(p *nui.Page, d client.Deliverable) nui.Data[ui.ImageSource] {
	ref := "dlv:" + d.ID
	return nui.Load(p.App, "image:"+ref+":"+itoa(d.Version), func(ctx context.Context, s client.Source) (ui.ImageSource, error) {
		_, b, err := s.File(ctx, ref)
		if err != nil {
			return nil, err
		}
		return ui.DecodeImage(b)
	})
}

func thumb(c *ui.Context, p *nui.Page, d client.Deliverable) {
	k := nui.Tok(c)
	if d.Kind == "image" {
		if img := image(p, d); img.Ready && img.Err == nil && img.Value != nil {
			ui.Image(c, img.Value).Fit(ui.Cover).Grow(1).AlignSelf(ui.Stretch)
			return
		}
	}
	icon := kindIcon[d.Kind]
	if icon == "" {
		icon = "doc"
	}
	nui.Icon(c, icon, 34).TextColor(k.Text3)
}

// saveName is the file name a deliverable saves as.
func saveName(d client.Deliverable) string {
	if d.Path != "" {
		return path.Base(d.Path)
	}
	return d.Title
}
