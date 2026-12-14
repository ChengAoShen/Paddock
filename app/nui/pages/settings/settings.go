// Package settings is the native Settings page (frontend/src/pages/
// settings.tsx): appearance, data source, the app's own updates, approval rules, notifications and privacy.
//
// It is the reference page: copy its patterns.
//
//   - Register the page in init with its route head and English title.
//   - Build from the App's state every frame: p.App.Settings(),
//     p.Workspace(). Change settings with p.App.SaveSettings, act with
//     p.App.Do, read anything else with nui.Load (rules.go).
//   - Keep the page's own state (a busy flag, a form being edited) in a
//     struct held by ui.Local on the page's root element.
//   - Every string goes through nui.T; check the Chinese exists in zh.ts.
//   - Colors, sizes and radii come from nui.Tok(c) and nui's constants.
//   - Optional abilities of the shell are type assertions on
//     p.App.Backend(): hide what is missing.
package settings

import (
	"context"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "settings", Title: "Settings", View: view})
}

// state is the page's own, kept while it shows (ui.Local).
type state struct {
	busy string // the action running: "check", "now", "rollback", "shell"
	msg  string // its error
	rule *ruleForm
	by   string  // the rules shown: "" (all), "agent", "project", "device", "pattern"
	net  netForm // the Network section (network.go)
	lan  lanForm // sharing the pool on the local network (lanshare.go)
	// sec is the category chosen (sections.go); asked, the link already
	// followed; jump, a phone's list still to scroll to it.
	sec   section
	asked string
	jump  bool
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c)
	st := ui.Local(root, "settings", func() state { return state{} })
	cur := chosen(p, st)
	root.Children(func() {
		if listed(p) {
			// One list, the categories in order under their headers.
			if p.Phone {
				nui.PhoneTitle(c, p, nui.T("Settings"))
			} else {
				nui.PageHead(c, nui.T("Settings"), "", nil)
			}
			for _, s := range sections(p) {
				h := ui.Text(c.Key("head-"+string(s)), s.title()).FontSize(nui.FSH2).FontWeight(600).TextColor(nui.Tok(c).Text).Padding(22, 4, 0, 4)
				if st.jump && s == cur && s != sections(p)[0] {
					h.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollStart})
				}
				ui.Column(c.Key("sec-" + string(s))).Children(func() { sectionBody(c, p, st, s) })
			}
			st.jump = false
			if st.msg != "" {
				nui.ErrorText(c, st.msg).Margin(12, 0, 0, 0)
			}
			return
		}
		st.jump = false
		nui.PageHead(c, nui.T("Settings"), "", nil)
		ui.Row(c).Gap(dirGap).AlignItems(ui.Start).Children(func() {
			directory(c, p, st, cur)
			ui.Column(c.Key("sec-" + string(cur))).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, cur.title()).FontSize(nui.FSH2).FontWeight(600).TextColor(nui.Tok(c).Text).Padding(6, 4, 0, 4)
				sectionBody(c, p, st, cur)
				if st.msg != "" {
					nui.ErrorText(c, st.msg).Margin(12, 0, 0, 0)
				}
			})
		})
	})
}

// run does a shell action off the main thread, noting that it is busy and
// what went wrong (settings.tsx's run).
func run(p *nui.Page, st *state, what string, fn func() error, done ...func(error)) {
	st.busy, st.msg = what, ""
	go func() {
		err := fn()
		p.App.Update(func() {
			st.busy = ""
			if err != nil {
				st.msg = nui.ErrText(err)
			}
			for _, d := range done {
				d(err)
			}
		})
	}()
}

func appearance(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	group(c, nui.T("Appearance"), func() {
		// A phone always opens on its first tab, the Overview (SPEC §9):
		// the choice is the computer's only.
		if !p.Phone {
			nui.SettingRow(c, nui.T("Use Overview as home page"), "", func() {
				on := s.HomeAsStart
				if nui.Toggle(c, &on).Label(nui.T("Use Overview as home page")).Changed() {
					p.App.SaveSettings(func(s *nui.Settings) { s.HomeAsStart = on })
				}
			})
		}
		nui.SettingRow(c, nui.T("Theme"), "", func() {
			theme := s.Theme
			if nui.Seg(c, &theme, nui.Opts("system", nui.T("System"), "light", nui.T("Light"), "dark", nui.T("Dark"))).Changed() {
				p.App.SaveSettings(func(s *nui.Settings) { s.Theme = theme })
			}
		})
		nui.SettingRow(c, nui.T("Accent color"), "", func() {
			accentSwatches(c, p, s.Accent)
		})
		nui.SettingRow(c, nui.T("Language"), "", func() {
			lang := s.Language
			if lang == "" {
				lang = "system"
			}
			opts := []nui.Option{{Value: "system", Label: nui.T("System")}, {Value: "en", Label: "English"}, {Value: "zh", Label: "简体中文"}}
			if nui.Dropdown(c, &lang, opts, nui.DropdownOpts{}).Changed() {
				if lang == "system" {
					lang = ""
				}
				p.App.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			}
		})
	})
}

// messages is how a message sent while the agent works goes by default:
// queued behind the turn (every agent can), or steered into it.
func messages(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	group(c, nui.T("Messages"), func() {
		other := "Ctrl+⏎"
		if ui.Cmd != ui.Ctrl {
			other = "⌘⏎"
		}
		title := nui.T("When the agent is working, Enter…")
		hint := nui.T("{0} does the other. Some agents can only queue.", other)
		if p.Phone {
			// A phone has the Send button and its menu, no keys to name.
			title = nui.T("When the agent is working, Send…")
			hint = nui.T("The button's menu has the other. Some agents can only queue.")
		}
		// The hint is the title's ⓘ: as a grey line it was squeezed by
		// the choice beside it, a word or two a line on a phone.
		nui.SettingRowTip(c, title, "", hint, func() {
			how := s.WorkingEnter
			if how != client.DeliverSteer {
				how = client.DeliverQueue
			}
			if nui.Seg(c, &how, nui.Opts(client.DeliverQueue, nui.T("Queue"), client.DeliverSteer, nui.T("Steer"))).Changed() {
				if how == client.DeliverQueue {
					how = ""
				}
				p.App.SaveSettings(func(s *nui.Settings) { s.WorkingEnter = how })
			}
		})
		// Was the conversation ⋯'s "Fold finished turns".
		tipRow(c, nui.T("Fold finished turns"), nui.T("A finished turn shows its answer; its work opens with a click"), func() {
			fold := !s.TurnsOpen
			if nui.Toggle(c, &fold).Label(nui.T("Fold finished turns")).Changed() {
				p.App.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = !fold })
			}
		})
	})
}

// accentSwatches are the accent choices as round swatches, the chosen one
// ringed.
func accentSwatches(c *ui.Context, p *nui.Page, chosen string) {
	k := nui.Tok(c)
	if chosen == "" {
		chosen = nui.DefaultAccent
	}
	ui.Row(c).Gap(8).Children(func() {
		for _, a := range nui.Accents {
			hex := a.Hex
			on := strings.EqualFold(chosen, hex)
			b := ui.ButtonBase(c.Key(hex)).Size(22, 22).Radius(11).Background(nui.ParseHex(hex, k.Accent)).
				Label(nui.T(a.Name)).Tooltip(nui.T(a.Name))
			if on {
				// The ring: the panel's color, then the accent's (box-shadow
				// 0 0 0 2px glass, 0 0 0 4px accent).
				b.Shadow(0, 0, 0, 4, nui.ParseHex(hex, k.Accent)).Shadow(0, 0, 0, 2, k.SheetBG)
			} else if k.Dark {
				// a light edge: the darkest swatch is the panel's color in the dark
				b.InsetShadow(0, 0, 0, 1, ui.RGBA(255, 255, 255, .22))
			} else {
				b.InsetShadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, .12))
			}
			if b.Clicked() {
				p.App.SaveSettings(func(s *nui.Settings) { s.Accent = hex })
			}
		}
	})
}

// sourceShown: the Source row shows. The Source is the sample, or one of
// two roles. "live" (this computer) makes this computer the Hub: agents
// run here, other computers join it as nodes, phones pair with it. "hub"
// makes this device only a remote control of another computer's Hub. They
// are not combined. A release build on a desktop shows the choice only
// once this device has paired with a Hub (or is not on "live"); phones
// always use a paired Hub.
func sourceShown(p *nui.Page) bool {
	s := p.App.Settings()
	pf := p.App.Platform()
	return pf.Sample || pf.Phone || pf.Browser || s.Source != "live" || hasPairedHub(p)
}

// sourceRow is About's Source row (a row of a card list).
func sourceRow(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	pf := p.App.Platform()
	sub := nui.T("This machine is in another machine's network")
	switch s.Source {
	case "mock":
		sub = nui.T("A sample that moves on its own. Nothing runs.")
	case "live":
		sub = nui.T("This machine is the Hub")
	}
	hubLabel := nui.T("Another machine's network")
	if name := currentHubName(p); name != "" {
		hubLabel = nui.T("{0} · another machine's network", name)
	}
	if s.Source == "hub" && !pf.Phone && !pf.Browser && !pf.Sample {
		// Joined to another machine's Hub: say which. Making this
		// machine the Hub is asked on Devices › Machines, this
		// machine's row, where running agents for that Hub stop first.
		name := currentHubName(p)
		if name == "" {
			name = nui.T("Another machine's network")
		}
		nui.SettingRow(c, nui.T("Source"), name, nil)
		return
	}
	if pf.Phone {
		// A phone's choice is the sample or its Hub, named as the
		// phone's other pages name it.
		hubLabel = nui.T("Hub")
		if name := currentHubName(p); name != "" {
			hubLabel = name
		}
	}
	control := func() {
		var opts []nui.Option
		if pf.Sample || s.Source == "mock" {
			opts = append(opts, nui.Option{Value: "mock", Label: nui.T("Sample")})
		}
		if !pf.Phone && !pf.Browser {
			opts = append(opts, nui.Option{Value: "live", Label: nui.T("This machine")})
		}
		if !pf.Browser {
			opts = append(opts, nui.Option{Value: "hub", Label: hubLabel})
		}
		src := s.Source
		if nui.Seg(c, &src, opts).Changed() {
			p.App.SetSource(src)
		}
	}
	if narrow(p) {
		// The text over the control, at the card's full width (beside
		// it, the words went one per line). One row of the card list:
		// no hairline between them.
		ui.Column(c).Children(func() {
			nui.SettingRow(c, nui.T("Source"), sub, nil)
			ui.Row(c).Padding(0, 14, 10, 14).Children(control)
		})
		return
	}
	nui.SettingRow(c, nui.T("Source"), sub, control)
}

// hasPairedHub: this device paired with at least one Hub (the Devices
// page's "Hubs this device can reach").
func hasPairedHub(p *nui.Page) bool {
	hl, ok := p.App.Backend().(nui.HubLinks)
	if !ok {
		return false
	}
	d := nui.Load(p.App, "settings:hubs", func(context.Context, client.Source) ([]nui.HubSummary, error) { return hl.Hubs() })
	return len(d.Value) > 0
}

// currentHubName is the name of the paired Hub the source points at
// ("" when none is known).
func currentHubName(p *nui.Page) string {
	hl, ok := p.App.Backend().(nui.HubLinks)
	if !ok {
		return ""
	}
	d := nui.Load(p.App, "settings:hubs", func(context.Context, client.Source) ([]nui.HubSummary, error) { return hl.Hubs() })
	for _, h := range d.Value {
		if h.Current || h.ID == p.App.Settings().Hub {
			return h.Name
		}
	}
	return ""
}

// about is the version, the app's updates (desktop) and the data source:
// a category of its own, or (fewer than 3 rows) the end of Storage &
// diagnostics, under its own head.
func about(c *ui.Context, p *nui.Page, st *state, joined bool) {
	pf := p.App.Platform()
	head := ""
	if joined {
		head = nui.T("About")
	}
	group(c, head, func() {
		os := pf.OS
		if os == "" {
			os = runtime.GOOS
		}
		nui.SettingRow(c, nui.T("Version"), "", func() {
			nui.Faint(c, "Paddock "+pf.ShellVersion+" · "+nui.PlatformName(os))
		})
		if !pf.Phone {
			up, has := p.App.Backend().(nui.ShellUpdates)
			tipRow(c, nui.T("Updates"), nui.T("Signed updates from paddock.ing"), func() {
				if nui.Btn(c, nui.T("Check for updates"), "", nui.BtnDefault, nui.BtnSm).Disabled(!has || st.busy == "shell").Clicked() && has {
					run(p, st, "shell", up.CheckShellUpdate)
				}
			})
		}
		if sourceShown(p) {
			sourceRow(c, p)
		}
	})
}

// remoteSection is the relay of this computer's Hub (desktop): on by
// default, off for the local network and private networks only. On the
// same local network a phone connects directly either way.
func remoteSection(c *ui.Context, p *nui.Page, st *state) {
	rs, ok := p.App.Backend().(nui.RelaySetting)
	pf := p.App.Platform()
	if !ok || pf.Phone || pf.Browser {
		return
	}
	d := nui.Load(p.App, "settings:relay", func(context.Context, client.Source) (bool, error) { return rs.RelayEnabled(), nil })
	group(c, nui.T("Phones & remote"), func() {
		tipRow(c, nui.T("Use the relay when the phone is not on the same network"),
			nui.T("End-to-end encrypted. On the same network the phone connects directly."), func() {
				on := nui.Chosen(p.App, "settings:relay", d.Value)
				if nui.Toggle(c, &on).Label(nui.T("Use the relay when the phone is not on the same network")).Disabled(!d.Ready || st.busy == "relay").Changed() {
					run(p, st, "relay", func() error {
						defer p.App.Update(func() { p.App.Reload("settings:relay") })
						return rs.SetRelayEnabled(on)
					}, nui.Choose(p.App, "settings:relay", !on, on))
				}
			})
	})
}

func notifications(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	group(c, nui.T("Notifications"), func() {
		row := func(label string, v bool, set func(*nui.NotifySettings, bool)) {
			nui.SettingRow(c.Key(label), nui.T(label), "", func() {
				on := v
				if nui.Toggle(c, &on).Label(nui.T(label)).Changed() {
					p.App.SaveSettings(func(s *nui.Settings) { set(&s.Notify, on) })
				}
			})
		}
		row("An agent needs approval", s.Notify.Approvals, func(n *nui.NotifySettings, v bool) { n.Approvals = v })
		row("A task finished", s.Notify.Done, func(n *nui.NotifySettings, v bool) { n.Done = v })
		row("An agent stopped with an error", s.Notify.Errors, func(n *nui.NotifySettings, v bool) { n.Errors = v })
		row("A subscription is nearly used up", s.Notify.Quota, func(n *nui.NotifySettings, v bool) { n.Quota = v })
		row("An agent messages you", s.Notify.Mentions, func(n *nui.NotifySettings, v bool) { n.Mentions = v })
	})
}
