package browser

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The page's cards: the browser and what runs it, what agents may do with
// it, and the Chrome extension.

func (p *page) statusCard() {
	k := nui.Tok()
	st := p.st.Get
	ctrl, hasCtrl := p.hb.(client.BrowserControl)
	kit.Card().Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(16)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(260), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					nui.Icon("globe", 18).Style(s.TextColor(k.Text2))
					ui.Text(func() string {
						if x := st(); !x.missing {
							return x.name
						}
						return nui.T("No browser found")
					}).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.MinWidth(0))
					ui.DynamicOn(func() pill {
						if st().missing {
							return pill{}
						}
						text, tone := stateOf(st())
						return pill{text, tone}
					}, pill.draw)
				})
				nui.ShownLine(func() string {
					switch x := st(); {
					case x.missing && x.hub:
						return nui.T("{0} has no Chrome, Edge, Chromium or Brave. Install one there.", p.machine())
					case x.missing:
						return nui.T("Install Chrome, Edge, Chromium or Brave, then come back")
					case x.hub && x.noDisplay:
						return nui.T("{0} has no screen. Open a tab below to see it here.", p.machine())
					}
					return ""
				}, nil, s.FontSize(nui.FSSm), s.TextColor(k.Text2))
				ui.Show(func() bool { return !p.hasExtension() }, p.more)
			})
			// Bringing a window to the front of another machine's screen
			// helps nobody here: only starting it and the emergency stop
			// and resume are offered there.
			ui.Show(func() bool { return !st().missing }, func() {
				ui.Row().Style(s.AlignSelf(s.Center), s.Gap(8)).Children(func() {
					can := func() bool { return !st().hub || hasCtrl }
					ui.Show(func() bool { return can() && st().stopped }, func() {
						nui.Btn(nui.T("Resume agent control"), "", nui.BtnDefault, nui.BtnMd).Disabled(p.off).OnClick(func() {
							p.act(func(ctx context.Context) error { return ctrl.ResumeBrowser(ctx) }, func(ctx context.Context, b *client.LocalBrowser) error { return b.Resume(ctx) })
						})
					})
					ui.Show(func() bool { return can() && st().running && !st().stopped }, func() {
						nui.Btn(nui.T("Stop agent control"), "", nui.BtnDanger, nui.BtnMd).Disabled(p.off).OnClick(func() {
							p.act(func(ctx context.Context) error { return ctrl.StopBrowser(ctx) }, func(ctx context.Context, b *client.LocalBrowser) error { return b.Stop(ctx) })
						})
					})
					ui.Show(func() bool { return !st().hub || !st().running }, func() {
						nui.Btn(func() string {
							if st().running {
								return nui.T("Bring to front")
							}
							return nui.T("Open browser")
						}, "", nui.BtnPrimary, nui.BtnMd).Disabled(p.off).OnClick(func() {
							p.act(func(ctx context.Context) error { return p.hb.OpenBrowser(ctx) }, func(ctx context.Context, b *client.LocalBrowser) error { return b.Open(ctx) })
						})
					})
				})
			})
		})
	})
}

// pill is a state to say, none while text is "".
type pill struct {
	text string
	tone nui.Tone
}

func (x pill) draw() {
	if x.text != "" {
		nui.Pill(x.text, x.tone).Style(s.NoShrink(true))
	}
}

// save changes this computer's settings of the browser.
func save(change func(x *client.BrowserSettings)) func(context.Context, *client.LocalBrowser) error {
	return func(_ context.Context, b *client.LocalBrowser) error {
		x := b.Settings
		change(&x)
		return b.SaveSettings(x)
	}
}

func (p *page) agentsCard() {
	st := p.st.Get
	ext, hasExt := p.hb.(client.BrowserExtensionAPI)
	ctrl, hasCtrl := p.hb.(client.BrowserControl)
	toggle := func(on func() bool, hub func(ctx context.Context, on bool) error, local func(x *client.BrowserSettings, on bool)) func() {
		return func() {
			nui.Toggle(on, func(on bool) {
				p.act(func(ctx context.Context) error { return hub(ctx, on) }, save(func(x *client.BrowserSettings) { local(x, on) }))
			}).Disabled(p.off)
		}
	}
	nui.CardList(func() {
		ui.Show(func() bool { return !st().hub || hasExt }, func() {
			nui.SettingRow(nui.T("Browser mode"), "", func() {
				nui.Seg(func() string {
					if m := st().mode; m != "" {
						return m
					}
					return "dedicated"
				}, nui.Opts("dedicated", nui.T("Dedicated Chrome"), "extension", nui.T("Everyday Chrome")), func(mode string) {
					p.act(func(ctx context.Context) error { return ext.SetBrowserMode(ctx, mode) }, func(ctx context.Context, b *client.LocalBrowser) error {
						if mode == "extension" {
							_, _ = b.EnsureExtension()
						}
						return save(func(x *client.BrowserSettings) { x.Mode = mode })(ctx, b)
					})
				}).Disabled(p.off)
			})
		})
		// What it gives and needs is the row's hover tip (SPEC §11.3).
		ui.DynamicOn(func() string {
			if st().hub {
				return nui.T("New conversations on {0} get browser tools. Needs Node.js there.", p.machine())
			}
			return nui.T("New conversations on this machine get browser tools. Needs Node.js.")
		}, func(tip string) {
			nui.SettingRowTip(nui.T("Let agents use this browser"), "", tip, toggle(func() bool { return st().agents },
				func(ctx context.Context, on bool) error { return p.hb.SetBrowserAgents(ctx, on) }, func(x *client.BrowserSettings, on bool) { x.Agents = &on }))
		})
		ui.Show(func() bool { return !st().hub || hasCtrl }, func() {
			set := func(key string) func(ctx context.Context, on bool) error {
				return func(ctx context.Context, on bool) error {
					return ctrl.SetBrowserSettings(ctx, map[string]bool{key: on})
				}
			}
			nui.SettingRow(nui.T("Show a border and a Stop button on the page"), "", toggle(func() bool { return st().controlOverlay },
				set("control_overlay"), func(x *client.BrowserSettings, on bool) { x.ControlOverlay = &on }))
			nui.SettingRow(nui.T("Slow down, as a person would"), "", toggle(func() bool { return st().humanLike },
				set("human_like"), func(x *client.BrowserSettings, on bool) { x.HumanLike = &on }))
		})
	}).Style(s.Margin(12, 0, 0, 0))
}

// hasExtension: the Chrome extension's card shows (a remote Hub from before
// the extension has none).
func (p *page) hasExtension() bool {
	_, ok := p.hb.(client.BrowserExtensionAPI)
	return !p.st.Get().hub || ok
}

// extensionCard is the Chrome extension: what it does, one Install
// button that is "Connected" once it is, and its manual steps folded
// under Details.
func (p *page) extensionCard() {
	ext, _ := p.hb.(client.BrowserExtensionAPI)
	k := nui.Tok()
	st := p.st.Get
	kit.Card().Style(s.Margin(12, 0, 0, 0), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
			// What it does is the title's hover tip (SPEC §11.3).
			ui.Row().Style(s.Grow(1), s.Basis(260), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
				nui.Icon("globe", 16).Style(s.TextColor(k.Text2))
				ui.Text(nui.T("Chrome extension (Paddock tab group)")).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.MinWidth(0)).
					Tooltip(nui.T("Reuses your everyday Chrome logins. Agents only work in Paddock's tab groups, one for each conversation."))
			})
			ui.Row().Style(s.Gap(8), s.AlignSelf(s.Center), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return st().canUpdate() }, func() {
					nui.Pill(nui.T("Update available"), nui.ToneWarn).Style(s.NoShrink(true))
					nui.Btn(nui.T("Update"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Update the Chrome extension")).Disabled(p.off).OnClick(func() {
						p.act(func(ctx context.Context) error {
							_, err := ext.InstallBrowserExtension(ctx)
							return err
						}, func(ctx context.Context, b *client.LocalBrowser) error {
							_, err := b.LaunchForExtensionInstall(ctx)
							return err
						})
					})
				})
				ui.Show(func() bool { return st().extConnected && !st().canUpdate() }, func() {
					ui.DynamicOn(func() int { return st().extTabs }, func(n int) { pill{nui.T("Connected · {0} tabs in group", n), nui.ToneOK}.draw() })
				})
				ui.Show(func() bool { return !st().extConnected && !st().canUpdate() }, func() {
					// Its worker sleeps while nobody needs it, and connects
					// when an agent asks: it checks in every minute
					// (extwake.go).
					ui.Show(func() bool { return st().extSilent }, func() {
						nui.Pill(nui.T("Not connected"), nui.ToneWarn).Style(s.NoShrink(true)).
							Tooltip(nui.T("Chrome is closed, or the extension was removed or turned off. Open Chrome; if it stays like this, install it again."))
					})
					ui.Show(func() bool { return st().extPaired && !st().extSilent }, func() {
						nui.Pill(nui.T("Paired · connects when needed"), nui.ToneGray).Style(s.NoShrink(true)).
							Tooltip(nui.T("The extension sleeps while no agent uses it. It checks in every minute and connects when an agent needs it."))
					})
					// A copy from the Chrome Web Store pairs with a code
					// (pair.go); this machine's Chrome only: a Hub's Chrome
					// is paired on its own machine.
					ui.Show(func() bool { return !st().hub }, func() { pairButton(p.Page) })
					ui.Show(func() bool { return !st().extPaired || st().extSilent }, func() {
						nui.Btn(nui.T("Install"), "", nui.BtnDefault, nui.BtnSm).Label(nui.T("Install the Chrome extension")).Disabled(p.off).
							OnClick(func() { openInstall(p.Page, st().hub, p.hb) })
					})
				})
			})
		})
		// Chrome reads the new files only when told to.
		ui.Show(func() bool { return st().canUpdate() }, func() {
			nui.Faint(nui.T("Update opens chrome://extensions. Press ↻ on Paddock's card there."))
		})
		p.more()
	})
}

// more is what few need, folded: the browser's profile, and the
// extension's folder and manual steps.
func (p *page) more() {
	k := nui.Tok()
	st := p.st.Get
	path := func(label string, at func() string) {
		nui.Faint(label).Style(s.NoShrink(true))
		ui.Text(func() string { return homeRel.ReplaceAllString(at(), "~") }).
			Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.SingleLine(true), s.MinWidth(0)).Tooltip(at)
	}
	nui.Btn(nui.T("Details"), func() string {
		if p.details.Get() {
			return "chevron.up"
		}
		return "chevron.down"
	}, nui.BtnGhost, nui.BtnXs).Style(s.AlignSelf(s.Start)).OnClick(func() { p.details.Set(!p.details.Peek()) })
	ui.Show(p.details, func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() { path(nui.T("Profile"), func() string { return st().profile }) })
			nui.Faint(func() string {
				if st().hub {
					return nui.T("Its own profile on {0}. Logins stay there.", p.machine())
				}
				return nui.T("Its own profile, apart from your everyday browser")
			})
			ui.Show(func() bool { return st().extDir != "" }, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					path(nui.T("Extension folder"), func() string { return st().extDir })
					nui.Btn(nui.T("Copy extension folder"), "content_copy", nui.BtnGhost, nui.BtnXs).OnClick(func() { copyText(p.Page, st().extDir) })
				})
			})
			ui.Show(func() bool { return st().extDir != "" || !st().hub }, func() {
				ui.Text(nui.T("1. Turn on Developer mode in chrome://extensions  2. Click Load unpacked and pick the opened folder.")).
					Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3))
			})
		})
	})
}

func copyText(p *nui.Page, text string) {
	ui.Current().WriteClipboard(text)
	p.App.Toast(nui.T("Copied"))
}
