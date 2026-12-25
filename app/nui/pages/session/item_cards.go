package session

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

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

// chevron is a fold's chevron, turned by turn degrees while open.
func chevron(icon string, size, turn float32, open func() bool) {
	ui.Box().Style(s.TextColor(nui.Tok().Text3), s.NoShrink(true), chevTurn, s.When(open, s.Rotate(turn))).Children(func() { nui.Icon(icon, size) })
}

var chevTurn = ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 150 * time.Millisecond}})

// foldHead is a fold's head: an icon and a few words.
func foldHead[V ui.StringValue](icon string, label V) func() {
	return func() {
		k := nui.Tok()
		nui.Icon(icon, 13).Style(s.TextColor(k.Text2))
		ui.Text(label).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true), s.Shrink(1))
	}
}

// fold is a folded item (.fold): its head with a chevron that turns as it
// opens, its body under it; dashed is a thought's (and Paddock's notes').
func (cv *convo) fold(key string, dashed bool, head, body func()) {
	k := nui.Tok()
	open := cv.opened(key)
	box := ui.Column().Style(s.Radius(nui.RTile), s.BorderWidth(1))
	if dashed {
		box.Style(s.BorderColor(k.Dash), s.BorderStyle(s.Dashed))
	} else {
		box.Style(s.BorderColor(k.FrostBorder), s.Background(k.FrostBG))
	}
	box.Children(func() {
		ui.ButtonBase().Style(s.Padding(10, 12), s.Gap(8), s.Justify(s.Start)).Expanded(open).OnClick(func() { cv.toggle(key) }).Children(func() {
			chevron("chevron.right", 11, 90, open)
			head()
		})
		ui.Show(open, func() { ui.Column().Style(s.Padding(0, 12, 10, 12)).Children(body) })
	})
}

// userBubble is the person's message (.bubble.user): text in the accent,
// its images and the files it attached. One sent while the agent worked and
// read by that turn says so under it.
func (cv *convo) userBubble(it *client.Item) {
	if !it.Steered {
		cv.userBubbleBody(it)
		return
	}
	ui.Column().Style(s.Gap(3)).Children(func() {
		cv.userBubbleBody(it)
		ui.Row().Style(s.Justify(s.End), s.Gap(4), s.Align(s.Center)).Children(func() {
			nui.Icon("bolt", 11).Style(s.TextColor(nui.Tok().Text3))
			nui.Faint(nui.T("Sent while working"))
		})
	})
}

func (cv *convo) userBubbleBody(it *client.Item) {
	k, wide, fs := nui.Tok(), float32(70), float32(nui.FSSm)
	if cv.p.Phone {
		wide, fs = 82, kit.PhoneTitle
	}
	ui.Row().Style(s.Justify(s.End)).Children(func() {
		kit.Fill(ui.Column().Style(s.MaxWidth(s.Percent(wide)), s.Padding(10, 14), s.Gap(8)), k.Accent, 16, 16, 4, 16).
			Style(s.SelectionColor(s.RGBA(255, 255, 255, .35))).Children(func() {
			if it.Text != "" {
				ui.Text(it.Text).Style(s.FontSize(fs), s.LineHeight(1.45), s.TextColor(k.AccentFG))
			}
			for _, ref := range imageRefs(nil, it.Images) {
				ui.ButtonBase().Style(s.MaxWidth(220), s.Radius(10), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .5))).Label(nui.T("Image")).Tooltip(nui.T("Open larger")).
					OnClick(func() { cv.st.viewer.Show(ref) }).Children(func() { picView(cv.p, ref, 220, 140) })
			}
			if len(it.Files) > 0 {
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, f := range it.Files {
						kit.Fill(ui.Row().Style(s.Height(28), s.MaxWidth(260), s.Padding(0, 9), s.Gap(6)), s.RGBA(255, 255, 255, .16), 8).Style(s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, .22))).Children(func() {
							nui.Icon("doc", 13).Style(s.TextColor(k.AccentFG))
							ui.Text(f).Style(s.FontSize(nui.FSSm), s.TextColor(k.AccentFG), s.SingleLine(true), s.Shrink(1))
						})
					}
				})
			}
		})
	})
}

// deliverable is a deliverable inline (.inlinedlv): an image as itself,
// else its kind's icon, name and path; it opens beside the conversation (a
// phone: in the deliverables page).
func (cv *convo) deliverable(it *client.Item) {
	k, p := nui.Tok(), cv.p
	id := it.Deliverable
	dl := nui.PickList(p, func(w *client.Workspace) *client.Deliverable {
		if w != nil {
			for i := range w.Deliverables {
				if w.Deliverables[i].ID == id {
					d := w.Deliverables[i]
					return &d
				}
			}
		}
		return nil
	})
	ui.DynamicOn(dl.Get, func(dl *client.Deliverable) {
		if dl == nil {
			return
		}
		if dl.Kind == "image" {
			cv.inlineImage(dl)
			return
		}
		nui.Frost(ui.ButtonBase()).Style(s.Padding(8), s.Gap(10), s.Radius(nui.RCard), s.Justify(s.Start), s.Hover(s.Background(k.Hover))).Label(dl.Title).OnClick(func() {
			if p.Phone {
				p.Go("/deliverables/" + dl.ID)
			} else {
				openDeliverableBeside(p, dl.ID) // panels.go
			}
		}).Children(func() {
			kit.Well(ui.Box().Style(s.Width(52), s.Height(52)), 8).Style(s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.TextColor(k.Text2)).Children(func() {
				nui.Icon(iconOr(kindIcon, dl.Kind, "doc"), 22)
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				nui.Faint(fmt.Sprintf("%s · v%d", nui.T("Deliverable"), dl.Version))
				ui.Text(dl.Title).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
				ui.Text(dl.Path).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
			})
			nui.Icon("chevron.right", 14).Style(s.TextColor(k.Text3))
		})
	})
}

// inlineImage is an image deliverable shown as the picture itself, as large
// as the column allows up to 360 high; a click opens the image viewer.
func (cv *convo) inlineImage(dl *client.Deliverable) {
	k := nui.Tok()
	ref := "dlv:" + dl.ID
	pic := inlineOf(cv.p, ref)
	ui.ButtonBase().Style(s.Radius(10), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(k.Hairline), s.MaxWidth(s.Percent(100))).Label(dl.Title).Tooltip(dl.Title).
		OnClick(func() { cv.st.viewer.Show(ref) }).Children(func() {
		ui.DynamicOn(pic, func(pic picLook) {
			w, h := float32(0), float32(0)
			if pic.img != nil {
				w, h = ui.ImageSize(pic.img)
			}
			if w <= 0 || h <= 0 {
				picPlace(pic, 240, 150)
				return
			}
			if h > 360 {
				w, h = w*360/h, 360
			}
			if w > 560 {
				w, h = 560, h*560/w
			}
			ui.Image(func() ui.ImageSource { return pic.img }).Fit(ui.Contain).Style(s.Width(w), s.Height(h), s.MaxWidth(s.Percent(100)))
		})
	})
}

// branchSwitch is where the conversation branches at an item: move between
// the branches.
func (cv *convo) branchSwitch(item string) {
	k, p := nui.Tok(), cv.p
	type branches struct {
		Names, IDs []string
		At         int
	}
	list := nui.PickList(p, func(w *client.Workspace) branches {
		a := cv.ag.Get()
		if w == nil || !cv.bits.Get().Forks[item] && a.OriginItem != item {
			return branches{}
		}
		origin := a.ID
		if a.OriginItem == item && a.Origin != "" {
			origin = a.Origin
		}
		first, ok := findAgent(w.Agents, origin)
		if !ok {
			first = a
		}
		var b branches
		add := func(x client.Agent) {
			n := nui.RoleName(x) + " · " + x.ProgramName
			if x.Origin != "" {
				n = "⑂ " + n
			}
			if x.ID == a.ID {
				b.At = len(b.IDs)
			}
			b.IDs, b.Names = append(b.IDs, x.ID), append(b.Names, n)
		}
		add(first)
		for _, x := range w.Agents {
			if x.Origin == origin && x.OriginItem == item {
				add(x)
			}
		}
		if len(b.IDs) < 2 {
			return branches{}
		}
		return b
	})
	ui.DynamicOnFunc(list.Get, func(b branches) {
		n := len(b.IDs)
		if n == 0 {
			return
		}
		line := func() { ui.Box().Style(s.Height(1), s.Grow(1), s.MinWidth(20), s.Background(k.Hairline)) }
		goTo := func(j int) func() { return func() { p.Replace("/session/" + b.IDs[(j+n)%n]) } }
		ui.Row().Style(s.Gap(8), s.TextColor(k.Text2)).Label(nui.T("Branches")).Children(func() {
			line()
			nui.IconBtn("chevron.left", nui.T("Previous branch"), 12).OnClick(goTo(b.At - 1))
			ui.Text(fmt.Sprintf("%s %d/%d", nui.T("Branch"), b.At+1, n)).Style(s.FontSize(nui.FSSm))
			nui.IconBtn("chevron.right", nui.T("Next branch"), 12).OnClick(goTo(b.At + 1))
			nui.Faint(strings.Join(b.Names, "  ·  ")).Style(s.SingleLine(true), s.MaxWidth(s.Percent(50)))
			line()
		})
	}, func(a, b branches) bool { return reflect.DeepEqual(a, b) })
}
