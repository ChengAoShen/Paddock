// Package browser is the native Browser page, inside Extensions
// (/library/browser): Paddock's own browser that agents drive
// (internal/browser). It says which browser it is, whether
// it runs and where its profile lives, opens it or brings it to the
// front, lists its open tabs with a picture of each (refreshed every few
// seconds while the page shows), and turns the agents' browser tools on
// or off.
//
// The browser is the one of the machine the agents run on: this computer
// when it is the Hub, and the Hub's machine when the app is paired with a
// remote Hub (the source's client.HubBrowser). There the page says whose
// browser it is, and a tab opens in a viewer (viewer.go) to sign in to
// sites from here.
package browser

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// homeRel is a home folder at a path's start, shown as ~ (as the
// projects' paths are); the profile's tooltip has the whole path.
var homeRel = regexp.MustCompile(`^(/Users/[^/]+|/home/[^/]+|[A-Za-z]:\\Users\\[^\\]+)`)

type localBrowserFactory struct{ newBrowser func() *client.LocalBrowser }

// SetLocalBrowser configures the local browser factory for this App.
func SetLocalBrowser(a *nui.App, newBrowser func() *client.LocalBrowser) {
	browserFactory(a).newBrowser = newBrowser
}

func browserFactory(a *nui.App) *localBrowserFactory {
	return nui.StateOf(a, "browser.factory", func() *localBrowserFactory {
		return &localBrowserFactory{newBrowser: client.NewLocalBrowser}
	})
}

// refresh is how often the status, the tabs and their pictures are read
// again while the page shows.
const refresh = 3 * time.Second

const statusKey = "browser:status"

// tab is an open page of the browser shown.
type tab struct {
	id, title, url string
	local          client.LocalTab // this computer's browser: how to reach the tab
}

type status struct {
	hub            bool   // the browser of a remote Hub's machine
	old            bool   // the remote Hub is older than this: this computer's browser shows instead
	machine        string // the Hub machine's name
	name           string // "Google Chrome"
	missing        bool   // no browser installed
	noDisplay      bool   // the Hub's machine has no screen: the browser has no window
	running        bool
	tabs           []tab
	agents         bool
	controlOverlay bool
	humanLike      bool
	stopped        bool
	mode           string
	extConnected   bool
	extPaired      bool // connected before: asleep now, not lost
	extDir         string
	extTabs        int
	profile        string
}

type state struct {
	ticking bool                // a refresh is scheduled
	shots   map[string]struct{} // tabs whose picture is loaded
	view    *viewer             // a tab of the Hub's browser open in the viewer
	details bool                // the profile, the extension's folder and its manual steps unfolded
}

// hubBrowser is the source's browser when the source is a remote Hub:
// that machine's, where the agents run.
func (s *state) ResetPageState() {
	if s.view != nil {
		s.view.close()
	}
}

func hubBrowser(s client.Source) (client.HubBrowser, bool) {
	if s == nil || s.Kind() != "hub" {
		return nil, false
	}
	hb, ok := s.(client.HubBrowser)
	return hb, ok
}

func readStatus(ctx context.Context, src client.Source, local func() *client.LocalBrowser) (status, error) {
	if hb, ok := hubBrowser(src); ok {
		bs, err := hb.BrowserStatus(ctx)
		switch {
		case errors.Is(err, client.ErrOldHub):
			// A Hub from before it shared its browser: today's page.
			st := localStatus(ctx, local)
			st.old = true
			return st, nil
		case err != nil:
			return status{}, err
		}
		mode := bs.Mode
		if mode == "" {
			mode = "dedicated"
		}
		st := status{hub: true, machine: bs.Machine, name: bs.Browser, missing: bs.Missing, noDisplay: bs.NoDisplay,
			running: bs.Running, agents: bs.Agents, controlOverlay: bs.ControlOverlay, humanLike: bs.HumanLike, stopped: bs.Stopped,
			mode: mode, extConnected: bs.ExtensionConnected, extPaired: bs.ExtensionPaired, extDir: bs.ExtensionDir, extTabs: bs.ExtensionTabs, profile: bs.Profile}
		for _, t := range bs.Tabs {
			st.tabs = append(st.tabs, tab{id: t.ID, title: t.Title, url: t.URL})
		}
		return st, nil
	}
	return localStatus(ctx, local), nil
}

func localStatus(ctx context.Context, local func() *client.LocalBrowser) status {
	b := local()
	st := status{
		agents:         b.Settings.AgentsOn(),
		controlOverlay: b.Settings.OverlayOn(),
		humanLike:      b.Settings.HumanLikeOn(),
		stopped:        b.Stopped(),
		mode:           b.Settings.EffectiveMode(),
		extDir:         b.ExtensionDir(),
		extPaired:      b.ExtPaired(),
		profile:        b.Profile(),
	}
	inst, err := b.Installed()
	st.name, st.missing = inst.Name, err != nil
	if v := b.Running(ctx); v != nil {
		st.running = true
		tabs, _ := b.Tabs(ctx)
		for _, t := range tabs {
			st.tabs = append(st.tabs, tab{id: t.ID, title: t.Title, url: t.URL, local: t})
		}
		if st.mode == "extension" {
			st.extConnected = true
			st.extTabs = len(st.tabs)
		}
	}
	return st
}

// can is what this device may do on the Hub.
func can(w *client.Workspace, need string) bool {
	rank := map[string]int{"view": 1, "approve": 2, "full": 3}
	p := "full"
	if w != nil && w.Hub.Perm != "" {
		p = w.Hub.Perm
	}
	return rank[p] >= rank[need]
}

// Content is the Browser page, inside Extensions at /library/browser (the
// official extension's page).
func Content(c *ui.Context, p *nui.Page) {
	root := ui.Column(c)
	ps := nui.StateOf(p.App, "browser.view", func() *state { return &state{shots: map[string]struct{}{}} })
	local := browserFactory(p.App).newBrowser
	hb, remote := hubBrowser(p.App.Backend().Source())
	w := p.Workspace()
	// The Hub machine's name, as the rest of the app calls it.
	hubName := ""
	if w != nil {
		hubName = w.Hub.Name
	}
	root.Children(func() {
		if ps.view != nil && (!remote || !can(w, "full")) {
			// The source changed, or this device may no longer use the
			// Hub in full: the viewer ends.
			ps.view.close()
			ps.view = nil
		}
		if remote && ps.view != nil {
			viewerView(c, p, ps, hb, root.LayoutBounds().W)
			return
		}
		// What it is is the head's hover tip (SPEC §11.3); the line under
		// the title is there only for another machine's browser, which it
		// names.
		sub, tip := "", nui.T("A browser for your agents. Sign in once and they reuse it.")
		if remote && hubName != "" {
			sub = nui.T("The agents' browser on {0}. Sign in once and they reuse it.", hubName)
			tip = sub
		}
		nui.PageHead(c, nui.T("Browser"), sub, nil).Tooltip(tip)
		InstallSheet(c, p)
		if (runtime.GOOS == "ios" || runtime.GOOS == "android") && !remote {
			nui.Empty(c, nui.T("Only on a desktop"), func() {
				ui.Text(c, nui.T("It runs on the Hub's machine")).TextAlign(ui.Center)
			})
			return
		}
		d := nui.Load(p.App, statusKey, func(ctx context.Context, src client.Source) (status, error) { return readStatus(ctx, src, local) })
		schedule(p, ps)
		if !d.Ready {
			nui.Loading(c)
			return
		}
		if d.Err != nil {
			// The Hub did not answer: say so, not an empty page.
			nui.Empty(c, nui.T("The browser on {0} cannot be reached", hubName), func() {
				ui.Text(c, nui.ErrText(d.Err)).TextAlign(ui.Center)
			})
			return
		}
		st := d.Value
		if st.hub {
			st.machine = cmp.Or(hubName, st.machine)
		}
		full := can(w, "full")
		if st.old {
			older := nui.OlderHubText(hubName, nui.HubRelease(w), p.App.Platform().Release)
			nui.Notice(c, nui.T("{0}. Below is this machine's browser, which the Hub's agents don't use.", older)).Margin(0, 0, 12, 0)
		}
		statusCard(c, p, st, hb, full)
		agentsCard(c, p, st, hb, full)
		extensionCard(c, p, st, hb, full)
		if st.missing {
			return
		}
		// A tab of the Hub's browser opens in the viewer: on a computer,
		// for devices that may use the Hub in full.
		viewable := st.hub && full && !p.Phone
		ui.Row(c).Margin(18, 0, 8, 0).Children(func() {
			nui.SectLabel(c, nui.T("Open tabs")).Grow(1)
			switch {
			case len(st.tabs) == 0:
			case viewable:
				nui.Faint(c, nui.T("Click a tab to see and use it from here"))
			case !st.hub:
				nui.Faint(c, nui.T("Click a tab to show it in the browser"))
			}
		})
		switch {
		case !st.running:
			nui.Empty(c, nui.T("The browser is closed"), func() {
				ui.Text(c, nui.T("It opens when an agent needs it")).TextAlign(ui.Center)
			})
		case len(st.tabs) == 0:
			nui.Empty(c, nui.T("No open tabs"), nil)
		default:
			nui.CardGrid(c, 240, 0, 12).Children(func() {
				for _, t := range st.tabs {
					tabCard(c.Key(t.id), p, ps, st, t, hb, viewable)
				}
			})
		}
	})
}

// schedule reads the status and the pictures again in a few seconds, as
// long as the page keeps showing.
func schedule(p *nui.Page, ps *state) {
	if ps.ticking {
		return
	}
	ps.ticking = true
	a := p.App
	time.AfterFunc(refresh, func() {
		a.Update(func() {
			ps.ticking = false
			a.Reload(statusKey)
			for id := range ps.shots {
				a.Reload(shotKey(id))
			}
			ps.shots = map[string]struct{}{}
		})
	})
}

func statusCard(c *ui.Context, p *nui.Page, st status, hb client.HubBrowser, full bool) {
	local := browserFactory(p.App).newBrowser
	k := nui.Tok(c)
	nui.Card(c).Padding(14, 16).Children(func() {
		ui.Row(c).Wrap().Gap(16).Children(func() {
			ui.Column(c).Grow(1).Basis(260).MinWidth(0).Gap(6).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					nui.Icon(c, "globe", 18).TextColor(k.Text2)
					name := st.name
					if st.missing {
						name = nui.T("No browser found")
					}
					ui.Text(c, name).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0)
					if !st.missing {
						text, tone := stateOf(st)
						nui.Pill(c, text, tone).Shrink(0)
					}
				})
				switch {
				case st.missing && st.hub:
					ui.Text(c, nui.T("{0} has no Chrome, Edge, Chromium or Brave. Install one there.", st.machine)).
						FontSize(nui.FSSm).TextColor(k.Text2)
				case st.missing:
					ui.Text(c, nui.T("Install Chrome, Edge, Chromium or Brave, then come back")).
						FontSize(nui.FSSm).TextColor(k.Text2)
				case st.hub && st.noDisplay:
					ui.Text(c, nui.T("{0} has no screen. Open a tab below to see it here.", st.machine)).
						FontSize(nui.FSSm).TextColor(k.Text2)
				}
				if !hasExtCard(st, hb) {
					details(c, p, st)
				}
			})
			switch {
			case st.missing:
			case st.hub:
				// Bringing a window to the front of another machine's
				// screen helps nobody here: only starting it and emergency
				// stop/resume are offered.
				bc, hasCtrl := hb.(client.BrowserControl)
				if !st.running || (hasCtrl && (st.running || st.stopped)) {
					ui.Row(c).AlignSelf(ui.Center).Gap(8).Children(func() {
						if hasCtrl && st.stopped {
							if nui.Btn(c, nui.T("Resume agent control"), "", nui.BtnDefault, nui.BtnMd).Disabled(!full).Clicked() && full {
								p.App.Do(func(ctx context.Context, _ client.Source) error {
									return bc.ResumeBrowser(ctx)
								}, func() { p.App.Reload(statusKey) })
							}
						} else if hasCtrl && st.running {
							if nui.Btn(c, nui.T("Stop agent control"), "", nui.BtnDanger, nui.BtnMd).Disabled(!full).Clicked() && full {
								p.App.Do(func(ctx context.Context, _ client.Source) error {
									return bc.StopBrowser(ctx)
								}, func() { p.App.Reload(statusKey) })
							}
						}
						if !st.running {
							if nui.Btn(c, nui.T("Open browser"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!full).Clicked() && full {
								p.App.Do(func(ctx context.Context, _ client.Source) error {
									return hb.OpenBrowser(ctx)
								}, func() { p.App.Reload(statusKey) })
							}
						}
					})
				}
			default:
				label := nui.T("Open browser")
				if st.running {
					label = nui.T("Bring to front")
				}
				ui.Row(c).AlignSelf(ui.Center).Gap(8).Children(func() {
					if st.stopped {
						if nui.Btn(c, nui.T("Resume agent control"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
							p.App.Do(func(ctx context.Context, _ client.Source) error {
								return local().Resume(ctx)
							}, func() { p.App.Reload(statusKey) })
						}
					} else if st.running {
						if nui.Btn(c, nui.T("Stop agent control"), "", nui.BtnDanger, nui.BtnMd).Clicked() {
							p.App.Do(func(ctx context.Context, _ client.Source) error {
								return local().Stop(ctx)
							}, func() { p.App.Reload(statusKey) })
						}
					}
					if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Clicked() {
						p.App.Do(func(ctx context.Context, _ client.Source) error {
							return local().Open(ctx)
						}, func() { p.App.Reload(statusKey) })
					}
				})
			}
		})
	})
}

func agentsCard(c *ui.Context, p *nui.Page, st status, hb client.HubBrowser, full bool) {
	local := browserFactory(p.App).newBrowser
	sub := nui.T("New conversations on this machine get browser tools. Needs Node.js.")
	if st.hub {
		sub = nui.T("New conversations on {0} get browser tools. Needs Node.js there.", st.machine)
	}
	nui.CardList(c, func() {
		extAPI, hasExt := hb.(client.BrowserExtensionAPI)
		if !st.hub || hasExt {
			nui.SettingRow(c, nui.T("Browser mode"), "", func() {
				mode := st.mode
				if mode == "" {
					mode = "dedicated"
				}
				seg := nui.Seg(c, &mode, nui.Opts("dedicated", nui.T("Dedicated Chrome"), "extension", nui.T("Everyday Chrome")))
				if st.hub {
					seg.Disabled(!full)
				}
				if !seg.Changed() || (st.hub && !full) {
					return
				}
				p.App.Do(func(ctx context.Context, _ client.Source) error {
					if st.hub {
						return extAPI.SetBrowserMode(ctx, mode)
					}
					b := local()
					s := b.Settings
					s.Mode = mode
					if mode == "extension" {
						_, _ = b.EnsureExtension()
					}
					return b.SaveSettings(s)
				}, func() { p.App.Reload(statusKey) })
			})
		}
		// What it gives and needs is the row's hover tip (SPEC §11.3).
		nui.SettingRowTip(c, nui.T("Let agents use this browser"), "", sub, func() {
			on := st.agents
			tg := nui.Toggle(c, &on)
			if st.hub {
				tg.Disabled(!full)
			}
			if !tg.Changed() || (st.hub && !full) {
				return
			}
			p.App.Do(func(ctx context.Context, _ client.Source) error {
				if st.hub {
					return hb.SetBrowserAgents(ctx, on)
				}
				b := local()
				s := b.Settings
				s.Agents = &on
				return b.SaveSettings(s)
			}, func() { p.App.Reload(statusKey) })
		})
		bc, hasCtrl := hb.(client.BrowserControl)
		if !st.hub || hasCtrl {
			nui.SettingRow(c, nui.T("Show control border and Stop button"), "", func() {
				on := st.controlOverlay
				tg := nui.Toggle(c, &on)
				if st.hub {
					tg.Disabled(!full)
				}
				if !tg.Changed() || (st.hub && !full) {
					return
				}
				p.App.Do(func(ctx context.Context, _ client.Source) error {
					if st.hub {
						return bc.SetBrowserSettings(ctx, map[string]bool{"control_overlay": on})
					}
					b := local()
					s := b.Settings
					s.ControlOverlay = &on
					return b.SaveSettings(s)
				}, func() { p.App.Reload(statusKey) })
			})
			nui.SettingRow(c, nui.T("Natural pacing between actions"), "", func() {
				on := st.humanLike
				tg := nui.Toggle(c, &on)
				if st.hub {
					tg.Disabled(!full)
				}
				if !tg.Changed() || (st.hub && !full) {
					return
				}
				p.App.Do(func(ctx context.Context, _ client.Source) error {
					if st.hub {
						return bc.SetBrowserSettings(ctx, map[string]bool{"human_like": on})
					}
					b := local()
					s := b.Settings
					s.HumanLike = &on
					return b.SaveSettings(s)
				}, func() { p.App.Reload(statusKey) })
			})
		}
	}).Margin(12, 0, 0, 0)
}

// hasExtCard: the Chrome extension's card shows (a remote Hub from before
// the extension has none).
func hasExtCard(st status, hb client.HubBrowser) bool {
	_, ok := hb.(client.BrowserExtensionAPI)
	return !st.hub || ok
}

// extensionCard is the Chrome extension: what it does, one Install
// button that is "Connected" once it is, and its manual steps folded
// under Details.
func extensionCard(c *ui.Context, p *nui.Page, st status, hb client.HubBrowser, full bool) {
	if !hasExtCard(st, hb) {
		return
	}
	k := nui.Tok(c)
	nui.Card(c).Padding(14, 16).Margin(12, 0, 0, 0).Gap(8).Children(func() {
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Basis(260).MinWidth(0).Gap(4).Children(func() {
				// What it does is the title's hover tip (SPEC §11.3).
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					nui.Icon(c, "globe", 16).TextColor(k.Text2)
					ui.Text(c, nui.T("Chrome extension (Paddock tab group)")).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0).
						Tooltip(nui.T("Reuses your everyday Chrome logins. Agents can only see and control tabs inside the blue Paddock tab group."))
				})
			})
			ui.Row(c).Gap(8).AlignSelf(ui.Center).Children(func() {
				if st.extConnected {
					nui.Pill(c, nui.T("Connected · {0} tabs in group", st.extTabs), nui.ToneOK).Shrink(0)
					return
				}
				if st.extPaired {
					// Its worker sleeps while nobody needs it, and connects
					// when an agent asks: it checks in every minute (extwake.go).
					nui.Pill(c, nui.T("Paired · connects when needed"), nui.ToneGray).Shrink(0).
						Tooltip(nui.T("The extension sleeps while no agent uses it. It checks in every minute and connects when an agent needs it."))
					if !st.hub {
						pairButton(c, p)
					}
					return
				}
				// A copy from the Chrome Web Store pairs with a code
				// (pair.go); this machine's Chrome only: a Hub's Chrome is
				// paired on its own machine.
				if !st.hub {
					pairButton(c, p)
				}
				if nui.Btn(c, nui.T("Install"), "", nui.BtnPrimary, nui.BtnSm).Label(nui.T("Install the Chrome extension")).Disabled(st.hub && !full).Clicked() && (!st.hub || full) {
					installExtension(c, p, st.hub, hb)
				}
			})
		})
		details(c, p, st)
	})
}

// details is what few need, folded: the browser's profile, and the
// extension's folder and manual steps.
func details(c *ui.Context, p *nui.Page, st status) {
	k := nui.Tok(c)
	ps := nui.StateOf(p.App, "browser.view", func() *state { return &state{shots: map[string]struct{}{}} })
	icon := "chevron.down"
	if ps.details {
		icon = "chevron.up"
	}
	if nui.Btn(c, nui.T("Details"), icon, nui.BtnGhost, nui.BtnXs).AlignSelf(ui.Start).Clicked() {
		ps.details = !ps.details
	}
	if !ps.details {
		return
	}
	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			nui.Faint(c, nui.T("Profile")).Shrink(0)
			ui.Text(c, homeRel.ReplaceAllString(st.profile, "~")).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().MinWidth(0).Tooltip(st.profile)
		})
		if st.hub {
			nui.Faint(c, nui.T("Its own profile on {0}. Logins stay there.", st.machine))
		} else {
			nui.Faint(c, nui.T("Its own profile, apart from your everyday browser"))
		}
		if st.extDir == "" && st.hub {
			return
		}
		if st.extDir != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				nui.Faint(c, nui.T("Extension folder")).Shrink(0)
				ui.Text(c, homeRel.ReplaceAllString(st.extDir, "~")).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().MinWidth(0).Tooltip(st.extDir)
				if nui.Btn(c, nui.T("Copy extension folder"), "content_copy", nui.BtnGhost, nui.BtnXs).Clicked() {
					c.Services().WriteClipboard(st.extDir)
					p.App.Toast(nui.T("Copied"))
				}
			})
		}
		ui.Text(c, nui.T("1. Turn on Developer mode in chrome://extensions  2. Click Load unpacked and pick the opened folder.")).
			FontSize(nui.FSXs).TextColor(k.Text3).Wrap()
	})
}

// stateOf is the browser's state in words and its tone (the one status
// colour table): not installed, connected to Chrome, running, stopped.
func stateOf(st status) (string, nui.Tone) {
	switch {
	case st.missing:
		return nui.T("Not installed"), nui.ToneGray
	case st.stopped:
		return nui.T("Agent control stopped"), nui.ToneWarn
	case st.mode == "extension" && st.extConnected:
		return nui.T("Connected to Chrome"), nui.ToneOK
	case st.mode == "extension" && st.extPaired:
		return nui.T("Paired with Chrome"), nui.ToneOK
	case st.running:
		return nui.T("Running"), nui.ToneOK
	}
	return nui.T("Not running"), nui.ToneGray
}

// Summary is the browser as the Extensions page's card says it: its
// state in words and tone, and whether there is something to install
// (Chrome's extension, in everyday-Chrome mode). It reads the page's own
// status, which starts nothing; ready is false while that loads.
func Summary(p *nui.Page) (text string, tone nui.Tone, install, ready bool) {
	if (runtime.GOOS == "ios" || runtime.GOOS == "android") && !isRemote(p) {
		return nui.T("Only on a desktop"), nui.ToneGray, false, true
	}
	local := browserFactory(p.App).newBrowser
	d := nui.Load(p.App, statusKey, func(ctx context.Context, src client.Source) (status, error) { return readStatus(ctx, src, local) })
	if !d.Ready || d.Err != nil {
		return "", nui.ToneGray, false, d.Ready
	}
	text, tone = stateOf(d.Value)
	return text, tone, d.Value.mode == "extension" && !d.Value.extConnected && !d.Value.extPaired && !d.Value.missing, true
}

// Install installs the Chrome extension from elsewhere (the Extensions
// page's card).
func Install(c *ui.Context, p *nui.Page) {
	hb, remote := hubBrowser(p.App.Backend().Source())
	installExtension(c, p, remote, hb)
}

func isRemote(p *nui.Page) bool {
	_, ok := hubBrowser(p.App.Backend().Source())
	return ok
}

// shotKey is a tab's picture: read again on the page's own schedule
// (schedule), not on every workspace change as well.
func shotKey(id string) string { return nui.KeepPrefix + "browser:shot:" + id }

// shotSide is the longest side a tab's picture is decoded at: its card
// is 140 pt high (a whole screenshot decoded is 20 MB and more).
const shotSide = 480

func tabCard(c *ui.Context, p *nui.Page, ps *state, st status, t tab, hb client.HubBrowser, viewable bool) {
	local := browserFactory(p.App).newBrowser
	k := nui.Tok(c)
	title := t.title
	if title == "" {
		title = t.url
	}
	b := nui.Frost(c, ui.ButtonBase(c).Radius(nui.RCard).Clip().AlignItems(ui.Stretch).Justify(ui.Start)).Label(title)
	b.Column()
	if b.Hovered() && (!st.hub || viewable) {
		b.Shadow(0, 4, 16, 0, k.GlassShadow)
	}
	b.Children(func() {
		ui.Box(c).Height(140).Shrink(0).Background(k.Well).Center().Clip().BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
			ps.shots[t.id] = struct{}{}
			img := nui.Load(p.App, shotKey(t.id), func(ctx context.Context, _ client.Source) (ui.ImageSource, error) {
				var data []byte
				var err error
				if st.hub {
					data, err = hb.BrowserShot(ctx, t.id)
				} else {
					data, err = local().Thumbnail(ctx, t.local, 480)
				}
				if err != nil {
					return nil, err
				}
				img, _, err := nui.DecodePicture(data, shotSide)
				return img, err
			})
			if img.Ready && img.Value != nil {
				ui.Image(c, img.Value).Fit(ui.Cover).Grow(1).AlignSelf(ui.Stretch)
			} else {
				nui.Icon(c, "globe", 30).TextColor(k.Text3)
			}
		})
		ui.Column(c).Padding(9, 11).Gap(3).Children(func() {
			ui.Text(c, title).FontWeight(600).TextColor(k.Text).SingleLine()
			nui.Faint(c, t.url).SingleLine()
		})
	})
	if !b.Clicked() {
		return
	}
	switch {
	case viewable:
		openViewer(p, ps, hb, t)
	case !st.hub:
		id := t.id
		p.App.Do(func(ctx context.Context, _ client.Source) error {
			return local().Activate(ctx, id)
		}, nil)
	}
}
