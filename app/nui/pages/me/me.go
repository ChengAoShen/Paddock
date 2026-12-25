// Package me is the phone's Me tab: the pages the other tabs do not show,
// a row each, and pairing with a Hub while there is none.
package me

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "me", Title: "Me", View: view})
}

func view(p *nui.Page) {
	nui.PhoneTitle(p, nui.T("Me"))
	ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, func() {
		ui.Column().Style(s.Gap(12)).Children(func() {
			// With no Hub the card that says how to pair comes first; with
			// one, it is on the devices' row.
			ui.Show(func() bool { return nui.Unpaired(p) }, func() { nui.PairCard(p) })
			// The pages the tabs do not show, from the sidebar's table (names,
			// icons, order): the rest of Work, the Resources, then Devices
			// and Settings (SPEC §9).
			work, res, end := nui.PhoneMeRows()
			for _, ids := range [][]string{work, res, end} {
				nui.CardList(func() {
					for _, id := range ids {
						navRow(p, nui.NavPageOf(id))
					}
				})
			}
			sample(p)
		})
	})
}

// hub is what the devices' row says: the Hub this phone follows.
type hub struct {
	name   string
	none   bool
	online bool
}

func hubOf(w *client.Workspace) hub {
	if w.Source == "none" {
		return hub{none: true}
	}
	return hub{name: w.Hub.Name, online: w.Hub.Online}
}

// navRow is a page's row; the devices' says whether the Hub answers.
func navRow(p *nui.Page, n nui.NavPage) {
	k := nui.Tok()
	label := n.Title(false)
	kit.PhoneRow(label).Style(s.MinHeight(48)).Children(func() {
		nui.Icon(n.Icon, 20).Style(s.TextColor(k.Text2), s.NoShrink(true))
		kit.PhoneText(label, 16, k.Text).Style(s.NoShrink(true))
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.End)).Children(func() {
			if n.ID == "devices" {
				ui.DynamicOn(nui.Pick(p, hubOf).Get, hubState)
			}
		})
		kit.PhoneMore()
	}).OnClick(func() { p.Go(n.Path) })
}

func hubState(h hub) {
	if h.none {
		kit.PhoneLine(nui.T("Not paired with a Hub yet"))
		return
	}
	tone, line := nui.ToneOK, nui.T("{0} connected", h.name)
	if !h.online {
		tone, line = nui.ToneGray, nui.T("{0} not connected", h.name)
	}
	ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
		nui.Dot(nui.ToneDot(tone), 8)
		kit.PhoneLine(line)
	})
}

// sample offers the sample workspace while the phone has no Hub (the
// platform says when: release builds only until one is paired), and a
// way back out of it.
func sample(p *nui.Page) {
	pf := p.App.Platform()
	in := nui.Pick(p, func(w *client.Workspace) bool { return w.Source == "mock" })
	link := func(label, to string) {
		kit.PhoneLink(label).Style(s.AlignSelf(s.Center)).OnClick(func() { p.App.SetSource(to) })
	}
	ui.DynamicOn(in.Get, func(in bool) {
		switch {
		case in && pf.Phone:
			link(nui.T("Leave the sample workspace"), "hub")
		case !in && pf.Sample:
			link(nui.T("Look around the sample workspace"), "mock")
		}
	})
}
