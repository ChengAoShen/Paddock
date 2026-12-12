// Package browser is the native Browser page: Paddock's own browser that
// agents drive (internal/browser). It says which browser it is, whether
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

func init() {
	nui.Register(nui.PageDef{Head: "browser", Title: "Browser", View: view})
}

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
	extDir         string
	extTabs        int
	profile        string
}

type state struct {
	ticking bool                // a refresh is scheduled
	shots   map[string]struct{} // tabs whose picture is loaded
	view    *viewer             // a tab of the Hub's browser open in the viewer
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
			mode: mode, extConnected: bs.ExtensionConnected, extDir: bs.ExtensionDir, extTabs: bs.ExtensionTabs, profile: bs.Profile}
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

func view(c *ui.Context, p *nui.Page) {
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
		sub := nui.T("A browser for your agents. Sign in once and they reuse it.")
		if remote && hubName != "" {
			sub = nui.T("The agents' browser on {0}. Sign in once and they reuse it.", hubName)
		}
		nui.PageHead(c, nui.T("Browser"), sub, nil)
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
						ui.Row(c).Gap(5).Shrink(0).Children(func() {
							switch {
							case st.stopped:
								nui.Dot(c, k.Orange, 7)
								nui.Faint(c, nui.T("Agent control stopped"))
							case st.running:
								nui.Dot(c, k.Green, 7)
								nui.Faint(c, nui.T("Running"))
							default:
								nui.Dot(c, k.Gray, 7)
								nui.Faint(c, nui.T("Not running"))
							}
						})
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
				ui.Row(c).Gap(6).Children(func() {
					nui.Faint(c, nui.T("Profile")).Shrink(0)
					ui.Text(c, homeRel.ReplaceAllString(st.profile, "~")).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().MinWidth(0).Tooltip(st.profile)
				})
				if st.hub {
					nui.Faint(c, nui.T("Its own profile on {0}. Logins stay there.", st.machine))
				} else {
					nui.Faint(c, nui.T("Its own profile, apart from your everyday browser"))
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
			nui.SettingRow(c, nui.T("Browser mode"), nui.T("Use Paddock's isolated Chrome or your everyday Chrome via the Paddock tab-group extension."), func() {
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
		nui.SettingRow(c, nui.T("Let agents use this browser"), sub, func() {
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
			nui.SettingRow(c, nui.T("Show control border and Stop button"), nui.T("Highlights agent-controlled tabs with a border, Stop button, and click ripples."), func() {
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
			nui.SettingRow(c, nui.T("Natural pacing between actions"), nui.T("Adds a brief pause before clicks and typing so actions stay easy to follow."), func() {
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

func extensionCard(c *ui.Context, p *nui.Page, st status, hb client.HubBrowser, full bool) {
	extAPI, hasExt := hb.(client.BrowserExtensionAPI)
	if st.hub && !hasExt {
		return
	}
	local := browserFactory(p.App).newBrowser
	k := nui.Tok(c)
	nui.Card(c).Padding(14, 16).Margin(12, 0, 0, 0).Gap(8).Children(func() {
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					nui.Icon(c, "globe", 16).TextColor(k.Text2)
					ui.Text(c, nui.T("Chrome extension (Paddock tab group)")).FontWeight(600).TextColor(k.Text)
					ui.Row(c).Gap(5).Shrink(0).Children(func() {
						if st.extConnected {
							nui.Dot(c, k.Green, 7)
							nui.Faint(c, nui.T("Connected · {0} tabs in group", st.extTabs))
						} else {
							nui.Dot(c, k.Gray, 7)
							nui.Faint(c, nui.T("Waiting for extension"))
						}
					})
				})
				ui.Text(c, nui.T("Reuses your everyday Chrome logins. Agents can only see and control tabs inside the blue Paddock tab group.")).
					FontSize(nui.FSSm).TextColor(k.Text2).Wrap()
				ui.Text(c, nui.T("1. Turn on Developer mode in chrome://extensions  2. Click Load unpacked and pick the opened folder.")).
					FontSize(nui.FSXs).TextColor(k.Text3).Wrap()
			})
			ui.Row(c).Wrap().Gap(8).AlignSelf(ui.Center).Children(func() {
				if st.extDir != "" {
					if nui.Btn(c, nui.T("Copy extension folder"), "content_copy", nui.BtnDefault, nui.BtnSm).Clicked() {
						c.Services().WriteClipboard(st.extDir)
						p.App.Toast(nui.T("Copied"))
					}
				}
				if nui.Btn(c, nui.T("Install in Chrome"), "open", nui.BtnPrimary, nui.BtnSm).Disabled(st.hub && !full).Clicked() && (!st.hub || full) {
					p.App.Do(func(ctx context.Context, _ client.Source) error {
						if st.hub {
							_, err := extAPI.InstallBrowserExtension(ctx)
							return err
						}
						dir, err := local().LaunchForExtensionInstall(ctx)
						if dir != "" {
							p.App.Update(func() {
								c.Services().WriteClipboard(dir)
								if r, ok := p.App.Backend().(nui.Revealer); ok {
									r.Reveal(dir)
								}
							})
						}
						return err
					}, func() {
						p.App.Toast(nui.T("Opened chrome://extensions and copied extension folder"))
						p.App.Reload(statusKey)
					})
				}
			})
		})
	})
}

func shotKey(id string) string { return "browser:shot:" + id }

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
				img, _, err := nui.DecodePicture(data, 0)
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
