package agents

import (
	"net/url"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// A program's page on a phone (SPEC §9): the same settings as a computer's
// panel, a whole row each that says its value and opens what changes it, on
// a sheet; the ones used rarely are a page of their own
// (/agents?program=id&part=more).

// phone is the page; full: its settings are here to change.
func (d *panel) phone(full, more bool) {
	if more {
		if full {
			d.begin()
			d.rest()
			d.errors()
		}
		return
	}
	ui.Column().Style(s.Gap(12), s.MinWidth(0)).Children(func() {
		d.phoneInstall()
		if !d.pr.Installed || !full {
			return
		}
		d.begin()
		d.phoneStart()
		d.phoneTools()
		nui.CardList(func() {
			kit.PhoneSetting(nui.T("More"), "").OnClick(func() { d.p.Go("/agents?program=" + url.QueryEscape(d.pr.ID) + "&part=more") })
		})
		d.errors()
	})
}

// phoneInstall is its version, Install or Update, what it cannot do under
// Paddock, and the other machines that have it.
func (d *panel) phoneInstall() {
	pr := d.pr
	nui.CardList(func() {
		ui.Row().Style(s.MinHeight(60), s.Padding(8, 14), s.Gap(12), s.Align(s.Center)).Children(func() {
			nui.Logo(pr.Icon, pr.Name, 28)
			title, line := nui.T("Not installed"), ""
			update := pr.Installed && newer(pr)
			if pr.Installed {
				title = nui.T("Version") + " " + pr.Version
				if pr.Version == "" {
					title = nui.T("Installed")
				}
				switch {
				case pr.OutOfDate():
					line = nui.T("Update to {0} or later", pr.MinVersion)
				case update:
					line = nui.T("{0} available", pr.Latest)
				}
			}
			limit, _ := limitLine(pr)
			kit.PhoneTwo(func() {
				kit.PhoneHead(title)
				if line != "" {
					kit.PhoneLine(line)
				}
				if pr.Installed && limit != "" {
					ui.Text(limit).Style(s.FontSize(kit.PhoneSub), s.TextColor(nui.Tok().Text2))
				}
			})
			if (!pr.Installed || update) && pr.Install != "" {
				d.installButton(update)
			}
		})
		ui.For(d.others(), func(o other) string { return o.id }, func(o other) {
			kit.PhoneSetting(nui.T("Also on"), o.name).OnClick(func() { pickedMachine(d.p.App).Set(o.id) })
		})
	})
}

// choice is a setting with a few values, chosen on a sheet.
func (d *panel) choice(name string, value func() string, opts []nui.Option, set func(string)) {
	label := func() string {
		v := value()
		for _, o := range opts {
			if o.Value == v {
				return o.Label
			}
		}
		return v // one Paddock does not know shows as it is
	}
	nui.MenuButton(kit.PhoneSetting(name, label), func(m *nui.Menu) {
		m.Head(name)
		for _, o := range opts {
			m.Item(o.Label).Checked(value() == o.Value).OnClick(func() { set(o.Value) })
		}
	})
}

// phoneStart is what a new conversation starts with.
func (d *panel) phoneStart() {
	pr := d.pr
	modes, efforts := modesOf(pr), effortsOf(pr)
	pooled := client.RoutesByModel(pr.ID)
	opts := func(first string, choices [][2]string) []nui.Option {
		out := []nui.Option{{Label: first}}
		for _, c := range named(choices) {
			out = append(out, nui.Option{Value: c[0], Label: c[1]})
		}
		return out
	}
	head := nui.T("For new conversations")
	if pr.Tunable.Unverified {
		head += " · " + nui.T("not verified by Paddock")
	}
	kit.PhoneGroup(head, func() {
		if !pooled {
			d.choice(nui.T("Models through"), d.way, wayOpts(), d.takeWay)
		}
		nui.ModelPickerRow(kit.PhoneSetting(nui.T("Model"), func() string {
			if m := d.cur().Model; m != "" {
				return m
			}
			return nui.T("Agent's own default")
		}), func() string { return d.cur().Model }, d.models(), d.setModel)
		if len(modes) > 0 {
			d.choice(nui.T("Permissions"), func() string { return d.cur().Mode }, opts(nui.T("Agent's default"), modes), d.setMode)
		}
		if len(efforts) > 0 {
			d.choice(nui.T("Reasoning effort"), func() string { return d.cur().Effort }, opts(nui.T("Default"), efforts), d.setEffort)
		}
	})
	if !pooled {
		ui.Column().Style(s.Padding(0, 14), s.Gap(8)).Children(func() {
			ui.Text(func() string { return wayLine(d.way()) }).Style(s.FontSize(kit.PhoneSub), s.TextColor(nui.Tok().Text2))
			d.wiring()
		})
	}
	if pr.UserDefaultMode == "bypassPermissions" {
		// Not inherited: offered once; either answer is kept as the default
		// mode, which hides this.
		ui.Show(func() bool { return d.cur().Mode == "" }, func() {
			kit.Card().Children(func() {
				ui.Text(nui.T("Your Claude Code defaults to bypass. Paddock asks before changes.")).Style(s.FontSize(kit.PhoneSub), s.TextColor(nui.Tok().Text2))
				ui.Row().Style(s.Gap(10)).Children(func() {
					kit.PhoneBtn(nui.T("Dismiss"), nui.BtnDefault).OnClick(func() { d.setMode("default") })
					kit.PhoneBtn(nui.T("Use bypass here too"), nui.BtnDefault).OnClick(func() { d.setMode("bypassPermissions") })
				})
			})
		})
	}
}

// phoneTools are its tools: the rules, edited on a sheet, and what it is
// given from Extensions.
func (d *panel) phoneTools() {
	kit.PhoneGroup(nui.T("Tools"), func() {
		rules := func(name, hint string, part func(x *draft) *list) {
			open := ui.NewSignal(false)
			at := func() list { x := d.form.Get(); return *part(&x) }
			kit.PhoneSetting(name, func() string { return said(at()) }).OnClick(func() { open.Set(true) })
			kit.Sheet(open, name, func(func()) {
				d.chips(hint, at, func(l list) { d.form.Edit(func(x *draft) { *part(x) = l }) })
			}, nil)
		}
		if d.pr.Tunable.Tools {
			rules(nui.T("Allowed without asking"), nui.T("A tool or rule, such as Bash(git diff:*) or WebSearch"), func(x *draft) *list { return &x.allow })
			rules(nui.T("Never used"), nui.T("A tool or rule, such as Edit or Bash(rm *)"), func(x *draft) *list { return &x.deny })
		}
		n := d.servers()
		kit.PhoneSetting(nui.T("Team tools & MCP"), func() string { return nui.T("{0} servers", n.Get()) }).OnClick(func() { d.p.Go("/library") })
	})
}
