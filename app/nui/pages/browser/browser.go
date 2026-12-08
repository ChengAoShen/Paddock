// Package browser is the native Browser page: Paddock's own browser that
// agents drive (internal/browser). It says which browser it is, whether
// it runs and where its profile lives, opens it or brings it to the
// front, lists its open tabs with a picture of each (refreshed every few
// seconds while the page shows), and turns the agents' browser tools on
// or off.
package browser

import (
	"context"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/browser"
	"paddock/internal/config"
)

func init() {
	nui.Register(nui.PageDef{Head: "browser", Title: "Browser", MaxWidth: 1100, View: view})
}

// Local is the browser the page shows: this computer's, under Paddock's
// home. Tests replace it.
var Local = func() *browser.Browser { return browser.New(config.Home()) }

// refresh is how often the status, the tabs and their pictures are read
// again while the page shows.
const refresh = 3 * time.Second

const statusKey = "browser:status"

type status struct {
	install browser.Install
	missing bool // no browser installed
	running *browser.Version
	tabs    []browser.Tab
	agents  bool
	profile string
}

type state struct {
	ticking bool                // a refresh is scheduled
	shots   map[string]struct{} // tabs whose picture is loaded
}

func readStatus(ctx context.Context) (status, error) {
	b := Local()
	st := status{agents: b.Settings.AgentsOn(), profile: b.Profile()}
	inst, err := b.Installed()
	st.install, st.missing = inst, err != nil
	if st.running = b.Running(ctx); st.running != nil {
		st.tabs, _ = b.Tabs(ctx)
	}
	return st, nil
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c)
	ps := ui.Local(root, "browser", func() state { return state{shots: map[string]struct{}{}} })
	root.Children(func() {
		nui.PageHead(c, nui.T("Browser"), nui.T("A browser just for your agents. Sign in to sites here once; agents reuse the logins."), nil)
		if runtime.GOOS == "ios" || runtime.GOOS == "android" {
			nui.Empty(c, nui.T("Only on a computer"), func() {
				ui.Text(c, nui.T("Agents' browser runs on the computer that hosts the Hub.")).TextAlign(ui.Center)
			})
			return
		}
		d := nui.Load(p.App, statusKey, func(ctx context.Context, _ client.Source) (status, error) { return readStatus(ctx) })
		schedule(p, ps)
		if !d.Ready {
			nui.Loading(c)
			return
		}
		st := d.Value
		statusCard(c, p, st)
		agentsCard(c, p, st)
		if st.missing {
			return
		}
		ui.Row(c).Margin(18, 0, 8, 0).Children(func() {
			nui.SectLabel(c, nui.T("Open tabs")).Grow(1)
			if len(st.tabs) > 0 {
				nui.Faint(c, nui.T("Click a tab to show it in the browser"))
			}
		})
		switch {
		case st.running == nil:
			nui.Empty(c, nui.T("The browser is closed"), func() {
				ui.Text(c, nui.T("It opens by itself when an agent needs it, or click Open browser.")).TextAlign(ui.Center)
			})
		case len(st.tabs) == 0:
			nui.Empty(c, nui.T("No open tabs"), nil)
		default:
			nui.CardGrid(c, 240, 0, 12).Children(func() {
				for _, t := range st.tabs {
					tabCard(c.Key(t.ID), p, ps, t)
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

func statusCard(c *ui.Context, p *nui.Page, st status) {
	k := nui.Tok(c)
	nui.Card(c).Padding(14, 16).Children(func() {
		ui.Row(c).Wrap().Gap(16).Children(func() {
			ui.Column(c).Grow(1).Basis(260).MinWidth(0).Gap(6).Children(func() {
				ui.Row(c).Gap(8).Children(func() {
					nui.Icon(c, "globe", 18).TextColor(k.Text2)
					name := st.install.Name
					if st.missing {
						name = nui.T("No browser found")
					}
					ui.Text(c, name).FontWeight(600).TextColor(k.Text).SingleLine().MinWidth(0)
					if !st.missing {
						ui.Row(c).Gap(5).Shrink(0).Children(func() {
							if st.running != nil {
								nui.Dot(c, k.Green, 7)
								nui.Faint(c, nui.T("Running"))
							} else {
								nui.Dot(c, k.Gray, 7)
								nui.Faint(c, nui.T("Not running"))
							}
						})
					}
				})
				if st.missing {
					ui.Text(c, nui.T("Install Google Chrome, Microsoft Edge, Chromium or Brave, then come back here.")).
						FontSize(nui.FSSm).TextColor(k.Text2)
				}
				ui.Row(c).Gap(6).Children(func() {
					nui.Faint(c, nui.T("Profile")).Shrink(0)
					ui.Text(c, st.profile).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().MinWidth(0).Tooltip(st.profile)
				})
				nui.Faint(c, nui.T("Its own profile, apart from your everyday browser. Logins stay after it closes."))
			})
			if !st.missing {
				label := nui.T("Open browser")
				if st.running != nil {
					label = nui.T("Bring to front")
				}
				ui.Row(c).AlignSelf(ui.Center).Children(func() {
					if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Clicked() {
						p.App.Do(func(ctx context.Context, _ client.Source) error {
							return Local().Open(ctx)
						}, func() { p.App.Reload(statusKey) })
					}
				})
			}
		})
	})
}

func agentsCard(c *ui.Context, p *nui.Page, st status) {
	nui.CardList(c, func() {
		nui.SettingRow(c, nui.T("Let agents use this browser"),
			nui.T("New conversations on this computer get browser tools. Needs Node.js."), func() {
				on := st.agents
				if nui.Toggle(c, &on).Changed() {
					p.App.Do(func(context.Context, client.Source) error {
						b := Local()
						s := b.Settings
						s.Agents = &on
						return b.SaveSettings(s)
					}, func() { p.App.Reload(statusKey) })
				}
			})
	}).Margin(12, 0, 0, 0)
}

func shotKey(id string) string { return "browser:shot:" + id }

func tabCard(c *ui.Context, p *nui.Page, ps *state, t browser.Tab) {
	k := nui.Tok(c)
	title := t.Title
	if title == "" {
		title = t.URL
	}
	b := nui.Frost(c, ui.ButtonBase(c).Radius(nui.RCard).Clip().AlignItems(ui.Stretch).Justify(ui.Start)).Label(title)
	b.Column()
	if b.Hovered() {
		b.Shadow(0, 4, 16, 0, k.GlassShadow)
	}
	b.Children(func() {
		ui.Box(c).Height(140).Shrink(0).Background(k.Well).Center().Clip().BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
			ps.shots[t.ID] = struct{}{}
			img := nui.Load(p.App, shotKey(t.ID), func(ctx context.Context, _ client.Source) (ui.ImageSource, error) {
				data, err := Local().Thumbnail(ctx, t, 480)
				if err != nil {
					return nil, err
				}
				return ui.DecodeImage(data)
			})
			if img.Ready && img.Value != nil {
				ui.Image(c, img.Value).Fit(ui.Cover).Grow(1).AlignSelf(ui.Stretch)
			} else {
				nui.Icon(c, "globe", 30).TextColor(k.Text3)
			}
		})
		ui.Column(c).Padding(9, 11).Gap(3).Children(func() {
			ui.Text(c, title).FontWeight(600).TextColor(k.Text).SingleLine()
			nui.Faint(c, t.URL).SingleLine()
		})
	})
	if b.Clicked() {
		id := t.ID
		p.App.Do(func(ctx context.Context, _ client.Source) error {
			return Local().Activate(ctx, id)
		}, nil)
	}
}
