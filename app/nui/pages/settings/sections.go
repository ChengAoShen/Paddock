package settings

import (
	"context"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Settings is a directory of categories (PLAN-整修 (git history) 2.4): on a
// desktop the directory at the left and the chosen category at the right,
// each about one screen; on a phone one list, in the same order, each
// category under its header. The
// categories are the same whatever the machine has (About was at times the
// end of Storage & diagnostics).

// section is a category of Settings.
type section string

const (
	secGeneral section = "general" // appearance, language, home page, messages, notifications
	secAgents  section = "agents"  // remembered approvals, idle sleep, auto-merge
	secBot     section = "bot"     // the Secretary Bot
	secNetwork section = "network" // proxy, masking (the relay and the local network are on Devices)
	secStorage section = "storage" // storage, worktree folders, the log, diagnostics, reporting
	secAbout   section = "about"   // the version, updates, the data source
)

// sectionKey is the preference that remembers the category chosen.
const sectionKey = "settings:section"

// The directory's width and the room between it and the category.
const (
	dirW   = 184
	dirGap = 28
)

// sectionOrder is the categories in the directory's order.
func sectionOrder() []section {
	return []section{secGeneral, secAgents, secBot, secNetwork, secStorage, secAbout}
}

// sectionOf is the category a link's ?section= names: the categories'
// own names, and the names of the sections Settings had before them
// ("" when it names none).
func sectionOf(q string) section {
	switch q {
	case "general", "appearance", "language", "messages", "notifications", "home":
		return secGeneral
	case "agents", "teams", "idle", "automerge", "rules", "approvals":
		return secAgents
	case "bot", "secretary":
		return secBot
	case "network", "privacy", "proxy", "mask":
		return secNetwork
	case "storage", "cleanup", "worktrees", "diagnostics", "diagnose", "log", "logs", "report", "feedback":
		return secStorage
	case "about", "app", "updates", "version", "data", "source":
		return secAbout
	}
	return ""
}

// devicesLink is where a link to what moved to Devices goes (the relay,
// phones, the pool on the local network), "" for the rest.
func devicesLink(q string) string {
	switch q {
	case "relay", "remote", "phones":
		return "/devices?area=phones"
	case "lan", "share":
		return "/devices?area=machines"
	}
	return ""
}

// title is the category's name.
func (s section) title() string {
	switch s {
	case secAgents:
		return nui.T("Agents & teams")
	case secBot:
		return nui.T("Secretary Bot")
	case secNetwork:
		return nui.T("Network & privacy")
	case secStorage:
		return nui.T("Storage & diagnostics")
	case secAbout:
		return nui.T("About")
	}
	return nui.T("General")
}

// botShown: the Secretary Bot's category shows (a Hub that has it, full
// permission).
func (p *page) botShown() bool {
	w := p.Workspace()
	return w != nil && w.Secretary != nil && nui.Can(w, "full")
}

// sections are the categories shown, in order.
func (p *page) sections() []section {
	return slices.DeleteFunc(sectionOrder(), func(s section) bool { return s == secBot && !p.botShown() })
}

// resolve is the category that shows for the one asked for: General for
// none or one not shown.
func (p *page) resolve(want section) section {
	if slices.Contains(p.sections(), want) {
		return want
	}
	return secGeneral
}

// asked is the category the route says: ?section=, or ?diagnose= and
// ?report=, whose sheets are in Storage & diagnostics; "" for none.
func (p *page) asked() section {
	if p.Query("diagnose") != "" || p.Query("report") != "" {
		return secStorage
	}
	return sectionOf(p.Query("section"))
}

func view(np *nui.Page) {
	p := &page{Page: np, busy: ui.NewSignal(""), msg: ui.NewSignal("")}
	if hl, ok := p.App.Backend().(nui.HubLinks); ok {
		p.hubs = nui.Load(np, "settings:hubs", func(context.Context, client.Source) ([]nui.HubSummary, error) { return hl.Hubs() })
	}
	// What moved to Devices: an old link goes there.
	ui.Watch(func() string { return devicesLink(p.Query("section")) }, func(to, _ string) {
		if to != "" {
			p.Replace(to)
		}
	})
	p.sheets()
	// The category: the route's (a directory click replaces the route, so
	// back and forward and a second visit through the same link all work),
	// else the one chosen last.
	var last string
	p.App.LoadPref(sectionKey, &last)
	kept := ui.NewSignal(section(last))
	ui.Watch(p.asked, func(s, _ section) {
		if s != "" && s != kept.Peek() {
			kept.Set(s)
			p.App.SavePref(sectionKey, string(s))
		}
	})
	cur := func() section {
		if s := p.asked(); s != "" {
			return p.resolve(s)
		}
		return p.resolve(kept.Get())
	}
	failed := func() {
		ui.Show(func() bool { return p.msg.Get() != "" }, func() { nui.ErrorText(p.msg).Style(s.Margin(12, 0, 0, 0)) })
	}
	title := s.Of(s.FontSize(nui.FSH2), s.FontWeight(600), s.TextColor(nui.Tok().Text))
	ui.Column().Children(func() {
		ui.Show(p.listed, func() {
			// One list, the categories in order under their headers.
			if p.Phone {
				nui.PhoneTitle(np, nui.T("Settings"))
			} else {
				nui.PageHead(nui.T("Settings"), "", nil)
			}
			c := ui.Current()
			sections := ui.NewMemoFunc(p.sections, slices.Equal)
			ui.For(sections, func(s section) section { return s }, func(at section) {
				h := ui.Text(at.title()).Style(title, s.Padding(22, 4, 0, 4))
				// A link's category is scrolled to; the first is at the top.
				ui.Watch(func() bool { return p.asked() != "" && cur() == at }, func(on, _ bool) {
					if on && at != secGeneral {
						c.After(0, func() { h.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start}) })
					}
				})
				ui.Column().Children(func() { p.body(at) })
			})
			failed()
		}, func() {
			nui.PageHead(nui.T("Settings"), "", nil)
			ui.Row().Style(s.Gap(dirGap), s.Align(s.Start)).Children(func() {
				p.directory(cur)
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.DynamicOn(cur, func(at section) {
						// The Bot's name is said once, in the directory.
						if at != secBot {
							ui.Text(at.title()).Style(title, s.Padding(6, 4, 0, 4))
						}
						p.body(at)
					})
					failed()
				})
			})
		})
	})
}

// directory is the desktop's list of categories at the left.
func (p *page) directory(cur func() section) {
	k := nui.Tok()
	sections := ui.NewMemoFunc(p.sections, slices.Equal)
	ui.Column().Style(s.Width(dirW), s.NoShrink(true), s.Gap(2)).Label(nui.T("Settings")).Children(func() {
		ui.For(sections, func(s section) section { return s }, func(at section) {
			on := func() bool { return cur() == at }
			ui.ButtonBase().Style(s.Height(32), s.Padding(0, 10), s.Radius(nui.RTab), s.Justify(s.Start), s.TextColor(k.Text2), s.Hover(s.Background(k.Hover)), nui.SegOn(on)).
				Label(at.title()).AccessSelected(on).Children(func() { ui.Text(at.title()).Style(s.SingleLine(true)) }).
				OnClick(func() { p.Replace("/settings?section=" + string(at)) })
		})
	})
}

// body is a category's cards.
func (p *page) body(at section) {
	switch at {
	case secGeneral:
		p.appearance()
		p.timeZone() // timezone.go: 我的时区
		p.messages()
		p.notifications()
	case secAgents:
		p.rules() // rules.go: what people come here for, first
		p.teams() // idle.go
	case secBot:
		p.secretary() // secretary.go
	case secNetwork:
		p.network() // network.go
		p.privacy() // privacy.go
	case secStorage:
		p.storage()     // storage.go
		p.worktrees()   // worktrees.go
		p.diagnostics() // diagnose.go
	case secAbout:
		p.about()
	}
}

// group is a card of rows, under head where there is one; the first of a
// category has no room above it.
func group(head string, rows func()) {
	if head != "" {
		nui.GroupHead(head)
	} else {
		ui.Box().Style(s.Height(12))
	}
	nui.CardList(rows)
}

// tipRow is a settings row whose explanation is behind its title's ⓘ
// (INTERFACE.md rule 8: no small print that only explains).
func tipRow(title, tip string, control func()) { nui.SettingRowTip(title, "", tip, control) }

// wideRow is a row with a wide control (the data source's choice, the
// proxy's): beside its words, or under them, at the card's full width,
// where the category's column is too narrow (the words went one per line).
func (p *page) wideRow(title string, sub func() string, control func()) {
	narrow := func() bool {
		switch {
		case p.Phone:
			return true
		case p.listed():
			return p.Width() < 520
		}
		return p.Width()-dirW-dirGap < 520
	}
	ui.Show(narrow, func() {
		ui.Column().Children(func() { // one row of the card: no hairline between them
			nui.SettingRow(title, sub, nil)
			ui.Row().Style(s.Padding(0, 14, 10, 14)).Children(control)
		})
	}, func() { nui.SettingRow(title, sub, control) })
}

// listed: the categories show as one list under their headers (a phone,
// or a window too narrow for the directory beside a category).
func (p *page) listed() bool { return p.Phone || p.Width() > 0 && p.Width() < 640 }
