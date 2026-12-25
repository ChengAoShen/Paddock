// Package settings is the native Settings page (frontend/src/pages/
// settings.tsx): appearance, data source, the app's own updates, approval
// rules, notifications and privacy. Its categories are in sections.go.
package settings

import (
	"context"
	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "settings", Title: "Settings", View: view})
}

// page is the page while it shows.
type page struct {
	*nui.Page
	// hubs are the Hubs this device paired with (nil: none can be).
	hubs *nui.Loaded[[]nui.HubSummary]
	busy *ui.Signal[string] // the action running: "mask", "shell"
	msg  *ui.Signal[string] // its error, under the category
}

// run does a shell action off the main thread, noting that it is busy and
// what went wrong (settings.tsx's run); done, if given, hears how it went.
func (p *page) run(what string, fn func() error, done func(error)) {
	p.busy.Set(what)
	p.msg.Set("")
	p.App.Background(func() {
		err := fn()
		p.App.Update(func() {
			p.busy.Set("")
			if err != nil {
				p.msg.Set(nui.ErrText(err))
			}
			if done != nil {
				done(err)
			}
		})
	})
}

// ── What the Hub keeps ──────────────────────────────────────

// has: the source is an A (a Hub with the settings asked about).
func has[A any](p *page) bool {
	_, ok := p.App.Backend().Source().(A)
	return ok
}

// load reads a value from the source as an A.
func load[A, T any](p *page, key string, read func(ctx context.Context, api A) (T, error)) *nui.Loaded[T] {
	return nui.Load(p.Page, key, func(ctx context.Context, src client.Source) (T, error) {
		api, ok := src.(A)
		if !ok {
			var none T
			return none, client.ErrUnsupported
		}
		return read(ctx, api)
	})
}

// good: d was read, without an error.
func good[T any](d *nui.Loaded[T]) func() bool {
	return func() bool { v := d.Get(); return v.Ready && v.Err == nil }
}

// choice is a value the source keeps as the page shows it: what the person
// just chose, at once, while its save runs (nui.Chosen).
type choice[T comparable] struct {
	p   *page
	key string
	was func() T // as the source has it
}

func (c choice[T]) get() T { return nui.Chosen(c.p.App, c.key, c.was()) }

// put shows v and saves it to the source as an A; reload are the loads it
// changes.
func put[A any, T comparable](c choice[T], v T, save func(ctx context.Context, api A) error, reload ...string) {
	done := nui.Choose(c.p.App, c.key, c.was(), v)
	c.p.App.DoErr(func(ctx context.Context, src client.Source) error {
		api, ok := src.(A)
		if !ok {
			return client.ErrUnsupported
		}
		return save(ctx, api)
	}, func(err error) {
		done(err)
		for _, key := range reload {
			c.p.App.Reload(key)
		}
	})
}

// ── General ─────────────────────────────────────────────────

func (p *page) appearance() {
	set := p.App.Settings
	group(nui.T("Appearance"), func() {
		nui.SettingRow(nui.T("Theme"), "", func() {
			nui.Seg(func() string { return set().Theme }, nui.Opts("system", nui.T("System"), "light", nui.T("Light"), "dark", nui.T("Dark")), func(v string) {
				p.App.SaveSettings(func(s *nui.Settings) { s.Theme = v })
			})
		})
		nui.SettingRow(nui.T("Accent color"), "", p.accentSwatches)
		nui.SettingRow(nui.T("Language"), "", func() {
			nui.Dropdown(func() string {
				if l := set().Language; l != "" {
					return l
				}
				return "system"
			}, []nui.Option{{Value: "system", Label: nui.T("System")}, {Value: "en", Label: "English"}, {Value: "zh", Label: "简体中文"}}, nui.DropdownOpts{}, func(v string) {
				if v == "system" {
					v = ""
				}
				p.App.SaveSettings(func(s *nui.Settings) { s.Language = v })
			})
		})
	})
}

// messages is how a message sent while the agent works goes by default:
// queued behind the turn (every agent can), or steered into it.
func (p *page) messages() {
	set := p.App.Settings
	group(nui.T("Messages"), func() {
		title := nui.T("When the agent is working, Enter…")
		hint := nui.T("{0} does the other. Some agents can only queue.", nui.KeysText("⌘⏎"))
		if p.Phone {
			// A phone has the Send button and its menu, no keys to name.
			title = nui.T("When the agent is working, Send…")
			hint = nui.T("The button's menu has the other. Some agents can only queue.")
		}
		// The hint is the title's ⓘ: as a grey line it was squeezed by
		// the choice beside it, a word or two a line on a phone.
		tipRow(title, hint, func() {
			nui.Seg(func() string {
				if set().WorkingEnter == client.DeliverSteer {
					return client.DeliverSteer
				}
				return client.DeliverQueue
			}, nui.Opts(client.DeliverQueue, nui.T("Queue"), client.DeliverSteer, nui.T("Steer")), func(v string) {
				if v == client.DeliverQueue {
					v = ""
				}
				p.App.SaveSettings(func(s *nui.Settings) { s.WorkingEnter = v })
			})
		})
		// Was the conversation ⋯'s "Fold finished turns".
		fold := nui.T("Fold finished turns")
		tipRow(fold, nui.T("A finished turn shows its answer; its work opens with a click"), func() {
			nui.Toggle(func() bool { return !set().TurnsOpen }, func(on bool) {
				p.App.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = !on })
			}).Label(fold)
		})
	})
}

// accentSwatches are the accent choices as round swatches, the chosen one
// ringed.
func (p *page) accentSwatches() {
	k := nui.Tok()
	ui.Row().Style(s.Gap(8)).Children(func() {
		for _, a := range nui.Accents {
			col := nui.ParseHex(a.Hex, k.Accent)
			on := func() bool {
				at := p.App.Settings().Accent
				if at == "" {
					at = nui.DefaultAccent
				}
				return strings.EqualFold(at, a.Hex)
			}
			// A thin edge: in the dark a light one, as the darkest swatch is
			// the panel's color there. Chosen, a ring: the panel's color,
			// then the accent's.
			kit.Fill(ui.ButtonBase(), col, 11).Style(s.Width(22), s.Height(22),
				s.Shadow(s.BoxShadow{Spread: 1, Color: s.LightDark(s.RGBA(0, 0, 0, .12), s.RGBA(255, 255, 255, .22)), Inset: true}),
				s.When(on, s.Shadow(s.BoxShadow{Spread: 4, Color: col}, s.BoxShadow{Spread: 2, Color: k.SheetBG}))).
				Label(nui.T(a.Name)).Tooltip(nui.T(a.Name)).AccessSelected(on).OnClick(func() {
				p.App.SaveSettings(func(s *nui.Settings) { s.Accent = a.Hex })
			})
		}
	})
}

func (p *page) notifications() {
	group(nui.T("Notifications"), func() {
		row := func(label string, part func(n *nui.NotifySettings) *bool) {
			nui.SettingRow(label, "", func() {
				nui.Toggle(func() bool { n := p.App.Settings().Notify; return *part(&n) }, func(on bool) {
					p.App.SaveSettings(func(s *nui.Settings) { *part(&s.Notify) = on })
				}).Label(label)
			})
		}
		row(nui.T("An agent needs approval"), func(n *nui.NotifySettings) *bool { return &n.Approvals })
		row(nui.T("A task finished"), func(n *nui.NotifySettings) *bool { return &n.Done })
		row(nui.T("An agent stopped with an error"), func(n *nui.NotifySettings) *bool { return &n.Errors })
		row(nui.T("A subscription is nearly used up"), func(n *nui.NotifySettings) *bool { return &n.Quota })
		row(nui.T("An agent messages you"), func(n *nui.NotifySettings) *bool { return &n.Mentions })
	})
}

// ── About ───────────────────────────────────────────────────

// sourceShown: the Source row shows. The Source is the sample, or one of
// two roles. "live" (this computer) makes this computer the Hub: agents
// run here, other computers join it as nodes, phones pair with it. "hub"
// makes this device only a remote control of another computer's Hub. They
// are not combined. A release build on a desktop shows the choice only
// once this device has paired with a Hub (or is not on "live"); phones
// always use a paired Hub.
func (p *page) sourceShown() bool {
	pf := p.App.Platform()
	return pf.Sample || pf.Phone || pf.Browser || p.App.Settings().Source != "live" || p.hubs != nil && len(p.hubs.Value()) > 0
}

// hubName is the name of the paired Hub the source points at ("" when
// none is known).
func (p *page) hubName() string {
	if p.hubs == nil {
		return ""
	}
	for _, h := range p.hubs.Value() {
		if h.Current || h.ID == p.App.Settings().Hub {
			return h.Name
		}
	}
	return ""
}

// source is About's Source row (a row of a card list).
func (p *page) source() {
	pf := p.App.Platform()
	title := nui.T("Source")
	network := nui.T("Another machine's network")
	src := func() string { return p.App.Settings().Source }
	// Joined to another machine's Hub: say which. Making this machine the
	// Hub is asked on Devices › Machines, this machine's row, where running
	// agents for that Hub stop first.
	ui.Show(func() bool { return src() == "hub" && !pf.Phone && !pf.Browser && !pf.Sample }, func() {
		nui.SettingRow(title, func() string {
			if name := p.hubName(); name != "" {
				return name
			}
			return network
		}, nil)
	}, func() {
		p.wideRow(title, func() string {
			switch src() {
			case "mock":
				return nui.T("A sample that moves on its own. Nothing runs.")
			case "live":
				return nui.T("This machine is the Hub")
			}
			return nui.T("This machine is in another machine's network")
		}, func() {
			ui.DynamicOn(func() [2]string {
				// A phone's choice is the sample or its Hub, named as the
				// phone's other pages name it.
				hub := p.hubName()
				switch {
				case pf.Phone && hub == "":
					hub = nui.T("Hub")
				case !pf.Phone && hub == "":
					hub = network
				case !pf.Phone:
					hub = nui.T("{0} · another machine's network", hub)
				}
				sample := ""
				if pf.Sample || src() == "mock" {
					sample = nui.T("Sample")
				}
				return [2]string{hub, sample}
			}, func(names [2]string) {
				var opts []nui.Option
				if names[1] != "" {
					opts = append(opts, nui.Option{Value: "mock", Label: names[1]})
				}
				if !pf.Phone && !pf.Browser {
					opts = append(opts, nui.Option{Value: "live", Label: nui.T("This machine")})
				}
				if !pf.Browser {
					opts = append(opts, nui.Option{Value: "hub", Label: names[0]})
				}
				nui.Seg(src, opts, p.App.SetSource)
			})
		})
	})
}

// about is the version, the app's updates (desktop) and the data source.
func (p *page) about() {
	pf := p.App.Platform()
	group("", func() {
		os := pf.OS
		if os == "" {
			os = runtime.GOOS
		}
		nui.SettingRow(nui.T("Version"), "", func() { nui.Faint("Paddock " + pf.ShellVersion + " · " + nui.PlatformName(os)) })
		if !pf.Phone {
			up, ok := p.App.Backend().(nui.ShellUpdates)
			tipRow(nui.T("Updates"), nui.T("Signed updates from paddock.ing"), func() {
				nui.Btn(nui.T("Check for updates"), "", nui.BtnDefault, nui.BtnSm).Disabled(func() bool { return !ok || p.busy.Get() == "shell" }).
					OnClick(func() { p.run("shell", up.CheckShellUpdate, nil) })
			})
		}
		ui.Show(p.sourceShown, p.source)
	})
}
