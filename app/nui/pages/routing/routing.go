// Package routing is the native Routing & groups page: where requests
// go (the flow), the groups, the automatic ones first, a dry run of a
// request, when the gateway switches accounts, and its recent decisions.
package routing

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "routing", Title: "Routing & groups", MaxWidth: 100000, View: view})
}

// strategyName are the strategies' names, English.
var strategyName = map[string]string{"": "Smart", "smart": "Smart", "order": "In order", "rotate": "Round robin", "usage": "Least used first", "pace": "Pace quotas"}

// tiers are the difficulty tiers, in order, with their names.
var tiers = [][2]string{{"light", "Light tier"}, {"standard", "Standard tier"}, {"heavy", "Heavy tier"}}

var tierName = map[string]string{"light": "Light tier", "standard": "Standard tier", "heavy": "Heavy tier"}

// logRows bounds the routing log shown (the gateway keeps its last ones).
const logRows = 200

type state struct {
	flow   flowState
	ed     *editor // the group being made, edited or pinned
	del    string  // the group whose delete is being confirmed
	delErr error
	try    tryState
	im     importState
}

func tierRef(t *client.Tiers, k string) *string {
	switch k {
	case "light":
		return &t.Light
	case "standard":
		return &t.Standard
	}
	return &t.Heavy
}

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	root := ui.Column(c)
	st := ui.Local(root, "routing", func() state { return state{} })
	w := p.Workspace()
	root.Children(func() {
		more := func() {
			if w != nil && canEdit(w) {
				moreMenu(c, p, w, &st.im)
			}
		}
		if p.Phone {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Grow(1).Children(func() { nui.PhoneTitle(c, p, nui.T("Routing & groups")) })
				more()
			})
		} else {
			nui.PageHead(c, nui.T("Routing & groups"), nui.T("One name for several models; the right one is picked for you"), more)
		}
		if w == nil {
			nui.Loading(c)
			return
		}
		edit := canEdit(w)
		switch {
		case w.Hub.OldRouting:
			ui.Text(c, nui.T("Update Paddock on {0} to manage routing from here", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text3).Margin(0, 0, 12, 0)
		case !edit:
			ui.Text(c, nui.T("Changing routing needs full permission on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text3).Margin(0, 0, 12, 0)
		}
		if edit {
			importDialog(c, p, w, &st.im)
		}
		if len(w.Accounts) == 0 {
			nui.Card(c).Padding(14, 16).Margin(0, 0, 22, 0).Children(func() {
				ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, nui.T("Add a subscription and requests are routed to it automatically.")).TextColor(k.Text).Grow(1).Basis(240)
					if nui.Btn(c, nui.T("Subscriptions"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
						p.Go("/quotas")
					}
				})
			})
		} else {
			flowView(c, p, w, &st.flow)
		}
		groupsSection(c, p, w, st, edit)
		if !w.Hub.OldRouting {
			trySection(c, p, w, &st.try)
		}
		failoverCard(c, p, w, edit)
		// The log.
		nui.SectLabel(c, nui.T("Recent requests")).Margin(4, 0, 8, 0)
		if len(w.RouteLog) == 0 {
			nui.Empty(c, nui.T("No routing log"), func() {
				ui.Text(c, nui.T("Requests show here as agents work")).TextAlign(ui.Center)
			})
			return
		}
		routeLog(c, w.RouteLog)
	})
}

// canEdit: this machine is the Hub, or a device with full permission on
// one that has the routing routes. Otherwise the page only shows.
func canEdit(w *client.Workspace) bool {
	return (w.Hub.Perm == "" || w.Hub.Perm == "full") && !w.Hub.OldRouting
}

// failoverCard is when the gateway switches accounts.
func failoverCard(c *ui.Context, p *nui.Page, w *client.Workspace, edit bool) {
	k := nui.Tok(c)
	nui.Card(c).Padding(14, 16).Margin(0, 0, 22, 0).Children(func() {
		ui.Row(c).Wrap().Gap(16).Children(func() {
			ui.Column(c).Grow(1).Basis(240).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, nui.T("Switch accounts automatically")).FontWeight(600).TextColor(k.Text)
				ui.Text(c, nui.T("Switches to the next account when one fails")).
					FontSize(nui.FSSm).TextColor(k.Text3)
			})
			mode := w.Failover
			if mode == "" {
				mode = "on"
			}
			ui.Row(c).AlignSelf(ui.Center).Children(func() {
				if !edit {
					ui.Text(c, nui.T(failoverName[mode])).FontSize(nui.FSSm).TextColor(k.Text2)
					return
				}
				if nui.Seg(c, &mode, nui.Opts("on", nui.T("On"), "quota", nui.T("Only when out of quota"), "off", nui.T("Off"))).Changed() {
					m := mode
					p.App.Do(func(ctx context.Context, s client.Source) error {
						fs, ok := s.(client.FailoverSetter)
						if !ok {
							return client.ErrUnsupported
						}
						return fs.SetFailover(ctx, m)
					}, nil)
				}
			})
		})
	})
}

// routeLog is the table of recent requests (table.t): time, model with
// its tier, account, why, status, latency.
func routeLog(c *ui.Context, log []client.RouteEntry) {
	k := nui.Tok(c)
	if len(log) > logRows {
		log = log[:logRows]
	}
	// Columns: Time, Model, Account, Why (the rest), Status, Latency.
	cols := []ui.Track{ui.Fixed(88), ui.Fr(1.6).Min(170), ui.Fr(1).Min(120), ui.Fr(2).Min(120), ui.Fixed(64), ui.Fixed(72)}
	cell := func(e ui.Element) ui.Element { return e.Padding(0, 12).MinHeight(36).AlignItems(ui.Center).MinWidth(0) }
	card := nui.Card(c)
	// Narrower than its columns (a phone): it scrolls sideways.
	narrow := card.LayoutBounds().W > 0 && card.LayoutBounds().W < 660
	card.Children(func() {
		box := ui.Column(c).MinWidth(0)
		grid := func() ui.Element { return ui.Grid(c).ColumnTracks(cols...).MinWidth(0) }
		if narrow {
			box = ui.ScrollHorizontal(c).PaddingBottom(nui.ScrollGutter)
			grid = func() ui.Element { return ui.Grid(c).ColumnTracks(cols...).Width(660) }
		}
		box.Children(func() {
			grid().Children(func() {
				for i, h := range []string{"Time", "Model", "Account", "Why", "Status", "Latency"} {
					hc := ui.Row(c.Key(fmt.Sprint("h", i))).Padding(6, 12).BorderColor(k.Hairline).BorderWidth(0, 0, 1, 0)
					if i == 5 {
						hc.Justify(ui.End)
					}
					hc.Children(func() {
						ui.Text(c, nui.T(h)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text2).SingleLine()
					})
				}
				for i, r := range log {
					last := i == len(log)-1
					row := func(col int, build func()) {
						e := cell(ui.Row(c.Key([2]int{i, col})))
						if !last {
							e.BorderColor(k.Hairline).BorderWidth(0, 0, 1, 0)
						}
						if col == 5 {
							e.Justify(ui.End)
						}
						e.Children(build)
					}
					row(0, func() { ui.Text(c, clock(r.Time)).TextColor(k.Text2).SingleLine() })
					row(1, func() {
						ui.Row(c).Gap(4).MinWidth(0).Children(func() {
							ui.Text(c, r.Model).Font(nui.Mono).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
							if r.Tier != "" {
								n := tierName[r.Tier]
								if n == "" {
									n = r.Tier
								}
								nui.Chip(c, "", nui.T(n)).Tooltip(r.TierReason)
							}
						})
					})
					row(2, func() {
						ui.Row(c).Gap(4).MinWidth(0).Tooltip(r.Mask).Children(func() {
							nui.Logo(c, r.Icon, r.Account, 14)
							ui.Text(c, r.Account).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
						})
					})
					row(3, func() {
						why := r.Reason
						switch {
						case r.Decision != "":
							why = r.Decision
						case r.TierReason != "":
							why = r.TierReason + " · " + r.Reason
						}
						ui.Text(c, why).TextColor(k.Text2).SingleLine().Tooltip(why).MinWidth(0)
					})
					row(4, func() {
						s := client.StatusDone
						if r.Status >= 300 {
							s = client.StatusError
						}
						ui.Row(c).Gap(5).Children(func() {
							dot := k.Green
							if s == client.StatusError {
								dot = k.Red
							}
							nui.Dot(c, dot, 7)
							col := k.Text
							if s == client.StatusError {
								col = k.RedFG
							}
							ui.Text(c, fmt.Sprint(r.Status)).FontSize(11.5).FontWeight(550).TextColor(col)
						})
					})
					row(5, func() {
						ui.Text(c, fmt.Sprintf("%.2fs", float64(r.Latency)/1000)).TextColor(k.Text2).SingleLine()
					})
				}
			})
		})
	})
}

// clock is a time of day as lib.ts writes it: "03:22 PM", "15:22" in Chinese.
func clock(t time.Time) string {
	if nui.Lang() == "zh" {
		return t.Local().Format("15:04")
	}
	return t.Local().Format("03:04 PM")
}
