package settings

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Settings is a directory of categories (docs/archive/PLAN-整修.md 2.4): on a
// desktop the directory at the left and the chosen category at the right,
// each about one screen; on a phone one list, in the same order, each
// category under its header. A category of fewer than 3 rows joins its
// neighbour (About, where it has only the version and one more row, goes
// at the end of Storage & diagnostics).

// section is a category of Settings.
type section string

const (
	secGeneral section = "general" // appearance, language, home page, messages, notifications
	secAgents  section = "agents"  // idle sleep, auto-merge, cleanup, remembered approvals
	secBot     section = "bot"     // the Secretary Bot
	secNetwork section = "network" // proxy, masking (the relay and the local network are on Devices)
	secStorage section = "storage" // storage, cleanup, the log, diagnostics, reporting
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
	case "storage", "cleanup", "diagnostics", "diagnose", "log", "logs", "report", "feedback":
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
func botShown(p *nui.Page) bool {
	w := p.Workspace()
	return w != nil && w.Secretary != nil && nui.Can(w, "full")
}

// aboutCount is how many rows About has: the version, the app's updates
// on a desktop, and the data source where it shows.
func aboutCount(p *nui.Page) int {
	n := 1
	if !p.App.Platform().Phone {
		n++
	}
	if sourceShown(p) {
		n++
	}
	return n
}

// aboutOwn: About is a category of its own (3 rows or more); else it
// ends Storage & diagnostics.
func aboutOwn(p *nui.Page) bool { return aboutCount(p) >= 3 }

// sections are the categories shown, in order.
func sections(p *nui.Page) []section {
	var out []section
	for _, s := range sectionOrder() {
		if (s == secBot && !botShown(p)) || (s == secAbout && !aboutOwn(p)) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// resolve is the category that shows for the one asked for: General for
// none or one not shown, Storage & diagnostics for About joined to it.
func resolve(p *nui.Page, want section) section {
	switch {
	case want == secAbout && !aboutOwn(p):
		return secStorage
	case want == secBot && !botShown(p):
		return secGeneral
	}
	for _, s := range sectionOrder() {
		if s == want {
			return s
		}
	}
	return secGeneral
}

// chosen is the category to show. The route says it (?section=, or
// ?diagnose= and ?report=, whose sheets are in Storage & diagnostics: a
// directory click replaces the route, so back and forward and a second
// visit through the same link all work); without one, the category
// chosen last.
func chosen(p *nui.Page, st *state) section {
	q := p.Query("section")
	if p.Query("diagnose") != "" || p.Query("report") != "" {
		q = string(secStorage)
	}
	if s := sectionOf(q); s != "" {
		if link := p.Query("section") + "|" + p.Query("diagnose") + "|" + p.Query("report"); st.asked != link {
			st.asked, st.jump = link, true // a phone's list scrolls to it
		}
		if st.sec != s {
			st.sec = s
			p.App.SavePref(sectionKey, string(s))
		}
		return resolve(p, s)
	}
	if st.sec == "" {
		var s string
		p.App.LoadPref(sectionKey, &s)
		st.sec = section(s)
	}
	return resolve(p, st.sec)
}

// directory is the desktop's list of categories at the left.
func directory(c *ui.Context, p *nui.Page, st *state, cur section) {
	k := nui.Tok(c)
	ui.Column(c).Width(dirW).Shrink(0).Gap(2).Label(nui.T("Settings")).Children(func() {
		for _, s := range sections(p) {
			on := s == cur
			b := ui.ButtonBase(c.Key(string(s))).Height(32).Padding(0, 10).Radius(nui.RTab).Justify(ui.Start).Label(s.title())
			if on {
				b.Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow)
			} else if b.Hovered() {
				b.Background(k.Hover)
			}
			b.Children(func() {
				t := ui.Text(c, s.title()).SingleLine()
				if on {
					t.FontWeight(600).TextColor(k.Text)
				} else {
					t.TextColor(k.Text2)
				}
			})
			if b.Clicked() && !on {
				st.sec, st.asked = s, string(s)+"||"
				p.App.SavePref(sectionKey, string(s))
				p.Replace("/settings?section=" + string(s))
			}
		}
	})
}

// sectionBody is a category's cards.
func sectionBody(c *ui.Context, p *nui.Page, st *state, s section) {
	switch s {
	case secGeneral:
		appearance(c, p)
		timeZone(c, p) // timezone.go: 我的时区
		messages(c, p)
		notifications(c, p)
	case secAgents:
		teams(c, p)           // idle.go
		worktreeSection(c, p) // worktrees.go
		rules(c, p, st)
	case secBot:
		secretary(c, p) // secretary.go
	case secNetwork:
		network(c, p, st) // network.go
		privacy(c, p, st) // privacy.go
	case secStorage:
		storage(c, p)     // storage.go
		diagnostics(c, p) // diagnose.go
		if !aboutOwn(p) {
			about(c, p, st, true)
		}
	case secAbout:
		about(c, p, st, false)
	}
}

// group is a card of rows, under head where there is one; the first of a
// category has no room above it.
func group(c *ui.Context, head string, rows func()) {
	if head != "" {
		nui.GroupHead(c, head)
	} else {
		ui.Box(c).Height(12)
	}
	nui.CardList(c, rows)
}

// tipRow is a settings row whose explanation is behind its title's ⓘ
// (INTERFACE.md rule 8: no small print that only explains).
func tipRow(c *ui.Context, title, tip string, control func()) ui.Element {
	return nui.SettingRowTip(c, title, "", tip, control)
}

// narrow: the category's column is too narrow for a row's words beside
// a wide control (the data source's choice, the proxy's).
func narrow(p *nui.Page) bool {
	if p.Phone {
		return true
	}
	if listed(p) {
		return nui.PageRoom() < 520
	}
	return nui.PageRoom()-dirW-dirGap < 520
}

// listed: the categories show as one list under their headers (a phone,
// or a window too narrow for the directory beside a category).
func listed(p *nui.Page) bool {
	return p.Phone || (nui.PageRoom() > 0 && nui.PageRoom() < 640)
}

// hasSource: the source is a Hub (or the sample) with settings of its own.
func hasSource(p *nui.Page) bool {
	_, ok := p.App.Backend().Source().(client.SettingsAPI)
	return ok
}
