// Package me is the phone's Me tab (frontend/src/pages/phone.tsx): the
// Hub this phone follows and how it reaches it, pairing with a Hub by its
// code, the devices and the deliverables, and Settings.
package me

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "me", Title: "Me", View: view})
}

var (
	permName  = map[string]string{"view": "View only", "approve": "Approve", "full": "Full"}
	routeName = map[string]string{"local": "This machine", "lan": "Direct (LAN)", "private": "Private network", "direct": "Direct",
		"relay": "Through the relay", "offline": "Offline"}
)

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	w := p.Workspace()
	nui.PhoneTitle(c, p, nui.T("Me"))
	if w == nil {
		nui.Loading(c)
		return
	}
	row := func(icon, label string, trail func(), to string) {
		b := ui.ButtonBase(c.Key(label)).MinHeight(48).Padding(0, 14).Gap(12).Justify(ui.Start).Label(label)
		if b.Hovered() {
			b.Background(k.Hover)
		}
		b.Children(func() {
			nui.Icon(c, icon, 18).TextColor(k.Text2)
			ui.Text(c, label).FontSize(15).TextColor(k.Text).Grow(1)
			if trail != nil {
				trail()
			}
			nui.Icon(c, "chevron.right", 14).TextColor(k.Text3)
		})
		if b.Clicked() {
			p.Go(to)
		}
	}
	// The Hub comes first: the one this phone follows, and the way to
	// pair with another; with none, the card that says how to pair.
	nui.GroupHead(c, nui.T("Hub"))
	if nui.Unpaired(p) {
		nui.PairCard(c, p)
	} else {
		nui.CardList(c, func() {
			ui.Row(c).MinHeight(64).Padding(10, 14).Gap(12).Children(func() {
				nui.Icon(c, "link", 22).TextColor(k.Text2)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					name := w.Hub.Name
					var sub string
					switch w.Source {
					case "mock":
						sub = nui.T("Sample workspace")
					case "none":
						sub = nui.T("Not paired with a Hub yet")
						if name == "" {
							name = nui.T("No Hub")
						}
					default:
						var parts []string
						if r, ok := routeName[w.Hub.Link]; ok {
							parts = append(parts, nui.T(r))
						} else if w.Hub.Link != "" {
							parts = append(parts, w.Hub.Link)
						}
						if w.Hub.Encrypted {
							parts = append(parts, nui.T("end-to-end encrypted"))
						}
						if w.Hub.RelayLimit {
							parts = append(parts, nui.T("relay limit reached today"))
						}
						if pn, ok := permName[w.Hub.Perm]; ok {
							parts = append(parts, nui.T(pn))
						}
						sub = strings.Join(parts, " · ")
					}
					ui.Text(c, name).FontWeight(600).FontSize(15).TextColor(k.Text).SingleLine()
					nui.Muted(c, sub).FontSize(nui.FSSm).Wrap()
				})
				if w.Source != "none" {
					if w.Hub.Online {
						nui.Status(c, "running", nui.T("Connected"))
					} else {
						nui.Status(c, "done", nui.T("Offline"))
					}
				}
			})
			nui.PairRows(c, p)
		})
	}
	// Resources, as the computer's sidebar groups them (SPEC §9): the
	// phone's tabs are the work; everything else is here.
	nui.GroupHead(c, nui.T("Resources"))
	nui.CardList(c, func() {
		row("gauge.with.dots.needle.50percent", nui.T("Quotas"), nil, "/quotas")
		row("arrow.triangle.branch", nui.T("Routing"), nil, "/routing")
		row("cpu", nui.T("Agent programs"), nil, "/agents")
		row("laptopcomputer.and.iphone", nui.T("Devices"), nil, "/devices")
		row("books.vertical", nui.T("Extensions"), nil, "/library")
	})
	nui.CardList(c, func() {
		row("photo.on.rectangle", nui.T("Deliverables"), func() { nui.Faint(c, itoa(len(w.Deliverables))) }, "/deliverables")
		// One row: its own name is its head (a "Settings" head over a
		// "Settings" row said it twice).
		row("gearshape", nui.T("Settings"), nil, "/settings")
	}).MarginTop(8)
	sample(c, p, w.Source)
}

// sample offers the sample workspace while the phone has no Hub (the
// platform says when: release builds only until one is paired), and a
// way back out of it.
func sample(c *ui.Context, p *nui.Page, source string) {
	pf := p.App.Platform()
	switch {
	case source == "mock" && pf.Phone:
		nui.CardList(c, func() {
			nui.SettingRow(c, nui.T("Sample workspace"), nui.T("A sample team at work. Nothing runs."), func() {
				if nui.Btn(c, nui.T("Leave the sample"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.App.SetSource("hub")
				}
			})
		}).Margin(8, 0, 0, 0)
	case source != "mock" && pf.Sample:
		nui.CardList(c, func() {
			nui.SettingRow(c, nui.T("Look around first"), nui.T("A sample team at work. Nothing runs."), func() {
				if nui.Btn(c, nui.T("Try the sample"), "sparkle", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.App.SetSource("mock")
				}
			})
		}).Margin(8, 0, 0, 0)
	}
}

func itoa(n int) string {
	s := ""
	if n == 0 {
		return "0"
	}
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
