package session

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
	"strings"
)

// toggle opens or closes a fold, keeping the list where it is (rather
// than following the end as the row grows).
func toggle(st *state, id string) {
	st.open[id] = !st.open[id]
	st.list.HoldPlace()
}

// fold is a folded item (.fold): its head with a chevron that turns as it
// opens, its body under it; dashed is a thought's (and Paddock's notes').
func fold(c *ui.Context, st *state, id string, dashed bool, head, body func()) {
	k := nui.Tok(c)
	open := st.open[id]
	box := ui.Column(c).Radius(nui.RTile).Border(1, k.FrostBorder)
	if dashed {
		box.BorderColor(k.Dash).BorderStyle(ui.BorderDashed)
	} else {
		box.Background(k.FrostBG)
	}
	box.Children(func() {
		h := ui.ButtonBase(c).Padding(10, 12).Gap(8).Justify(ui.Start).Expanded(open)
		if h.Clicked() {
			toggle(st, id)
		}
		h.Children(func() {
			ui.Box(c).TextColor(k.Text3).Rotate(h.Animate("chev", b2f(open)*90, 150e6)).Children(func() { nui.Icon(c, "chevron.right", 11) })
			head()
		})
		if open {
			ui.Column(c).Padding(0, 12, 10, 12).Children(body)
		}
	})
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// userBubble is the person's message (.bubble.user): text in the accent,
// its images and the files it attached. One sent while the agent worked
// and read by that turn says so under it.
func userBubble(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	if !it.Steered {
		userBubbleBody(c, p, st, it)
		return
	}
	k := nui.Tok(c)
	ui.Column(c).Gap(3).Children(func() {
		userBubbleBody(c, p, st, it)
		ui.Row(c).Justify(ui.End).Gap(4).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "bolt", 11).TextColor(k.Text3)
			nui.Faint(c, nui.T("Sent while working"))
		})
	})
}

func userBubbleBody(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	k := nui.Tok(c)
	ui.Row(c).Justify(ui.End).Children(func() {
		ui.Column(c).MaxWidthPercent(70).Padding(10, 14).Gap(8).Radius(16, 16, 4, 16).Background(k.Accent).
			SelectionColor(ui.RGBA(255, 255, 255, .35)).Children(func() {
			if it.Text != "" {
				ui.Text(c, it.Text).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.AccentFG)
			}
			refs := imageRefs(nil, it.Images)
			for i, ref := range refs {
				b := ui.ButtonBase(c.Key(i)).MaxWidth(220).Radius(10).Clip().Border(1, ui.RGBA(255, 255, 255, .5)).Label(nui.T("Image")).Tooltip(nui.T("Open larger"))
				if b.Clicked() {
					st.openImage(refs, i)
				}
				b.Children(func() {
					picView(c, p, ref, 220, 140)
				})
			}
			if len(it.Files) > 0 {
				ui.Row(c).Gap(6).Wrap().Children(func() {
					for i, f := range it.Files {
						ui.Row(c.Key(i)).Height(28).MaxWidth(260).Padding(0, 9).Gap(6).Radius(8).
							Background(ui.RGBA(255, 255, 255, .16)).Border(1, ui.RGBA(255, 255, 255, .22)).Children(func() {
							nui.Icon(c, "doc", 13).TextColor(k.AccentFG)
							ui.Text(c, f).FontSize(nui.FSSm).TextColor(k.AccentFG).SingleLine().Shrink(1)
						})
					}
				})
			}
		})
	})
}

// deliverable is a deliverable inline (.inlinedlv): a thumbnail of an
// image, else its kind's icon; it opens in the deliverables page.
func deliverable(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it *client.Item) {
	k := nui.Tok(c)
	if w == nil {
		return
	}
	var dl *client.Deliverable
	for i := range w.Deliverables {
		if w.Deliverables[i].ID == it.Deliverable {
			dl = &w.Deliverables[i]
		}
	}
	if dl == nil {
		return
	}
	if dl.Kind == "image" {
		inlineImage(c, p, st, dl)
		return
	}
	b := nui.Frost(c, ui.ButtonBase(c)).Padding(8).Gap(10).Radius(nui.RCard).Justify(ui.Start).Label(dl.Title)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	if b.Clicked() {
		if p.Phone {
			p.Go("/deliverables/" + dl.ID)
		} else {
			openDeliverableBeside(p, dl.ID) // changes.go
		}
	}
	b.Children(func() {
		if dl.Kind == "image" {
			ui.Box(c).Size(120, 76).Radius(8).Clip().Shrink(0).Children(func() { picView(c, p, "dlv:"+dl.ID, 120, 76) })
		} else {
			ui.Box(c).Size(52, 52).Radius(8).Background(k.Well).Center().Shrink(0).TextColor(k.Text2).Children(func() {
				nui.Icon(c, iconOr(kindIcon, dl.Kind, "doc"), 22)
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			nui.Faint(c, fmt.Sprintf("%s · v%d", nui.T("Deliverable"), dl.Version))
			ui.Text(c, dl.Title).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Text(c, dl.Path).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		})
		nui.Icon(c, "chevron.right", 14).TextColor(k.Text3)
	})
}

// inlineImage is an image deliverable shown as the picture itself, as large
// as the column allows up to 360 high; a click opens the image viewer.
func inlineImage(c *ui.Context, p *nui.Page, st *state, dl *client.Deliverable) {
	k := nui.Tok(c)
	ref := "dlv:" + dl.ID
	pic := inlineOf(p, ref)
	b := ui.ButtonBase(c).Radius(10).Clip().Border(1, k.Hairline).MaxWidthPercent(100).Label(dl.Title).Tooltip(dl.Title)
	if b.Clicked() {
		st.openImage([]string{ref}, 0)
	}
	b.Children(func() {
		w, h := float32(0), float32(0)
		if pic.img != nil {
			w, h = ui.ImageSize(pic.img)
		}
		if w <= 0 || h <= 0 {
			picView(c, p, ref, 240, 150)
			return
		}
		if h > 360 {
			w, h = w*360/h, 360
		}
		if w > 560 {
			w, h = 560, h*560/w
		}
		ui.Image(c, pic.img).Fit(ui.Contain).Width(w).Height(h).MaxWidthPercent(100)
	})
}

// branchSwitch is where the conversation branches at an item: move
// between the branches.
func branchSwitch(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace, item string) {
	k := nui.Tok(c)
	origin := d.Agent.ID
	if d.Agent.OriginItem == item && d.Agent.Origin != "" {
		origin = d.Agent.Origin
	}
	var forks []client.Agent
	for _, a := range w.Agents {
		if a.Origin == origin && a.OriginItem == item {
			forks = append(forks, a)
		}
	}
	if len(forks) == 0 {
		return
	}
	first, ok := findAgent(w.Agents, origin)
	if !ok {
		first = d.Agent
	}
	list := append([]client.Agent{first}, forks...)
	i := 0
	var names []string
	for j, a := range list {
		if a.ID == d.Agent.ID {
			i = j
		}
		n := nui.RoleName(a) + " · " + a.ProgramName
		if a.Origin != "" {
			n = "⑂ " + n
		}
		names = append(names, n)
	}
	goTo := func(j int) { p.Replace("/session/" + list[(j+len(list))%len(list)].ID) }
	ui.Row(c).Gap(8).TextColor(k.Text2).Label(nui.T("Branches")).Children(func() {
		ui.Box(c).Height(1).Grow(1).MinWidth(20).Background(k.Hairline)
		if nui.IconBtn(c, "chevron.left", nui.T("Previous branch"), 12).Clicked() {
			goTo(i - 1)
		}
		ui.Text(c, fmt.Sprintf("%s %d/%d", nui.T("Branch"), i+1, len(list))).FontSize(nui.FSSm)
		if nui.IconBtn(c, "chevron.right", nui.T("Next branch"), 12).Clicked() {
			goTo(i + 1)
		}
		nui.Faint(c, strings.Join(names, "  ·  ")).SingleLine().MaxWidthPercent(50)
		ui.Box(c).Height(1).Grow(1).MinWidth(20).Background(k.Hairline)
	})
}

// openLink follows a link of the agent's text: a page of the app, a
// file (filelinks.go), else
// nothing (the web opens http links in the browser; MyGo's markdown does
// that itself when OnLink is not set, so it is set only for app paths).
func openLink(p *nui.Page, svc ui.Services, url string) {
	if to, ok := pagePath(url); ok {
		p.Go(to)
		return
	}
	if fp := linkedFile("", url); fp != "" {
		openFile(p, svc, fp, filesHere(p, p.Workspace(), ""))
		return
	}
	if ui.SafeToOpen(url) {
		svc.OpenURL(url)
	}
}

// relPath is the first of a tool's paths as the person names it: from the
// session's directory when it is under it.
func relPath(dir string, locs []string) string {
	if len(locs) == 0 {
		return ""
	}
	p := locs[0]
	if dir != "" {
		if rest, ok := strings.CutPrefix(p, strings.TrimRight(dir, "/")+"/"); ok {
			return rest
		}
	}
	return p
}
