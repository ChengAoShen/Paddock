// Package routing is the native Routing & groups page (frontend/src/pages/
// routing.tsx): when the gateway switches accounts, the model groups and
// their strategies or difficulty tiers, and its recent routing decisions.
package routing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "routing", Title: "Routing & groups", MaxWidth: 100000, View: view})
}

// strategyName are the strategies' names, English.
var strategyName = map[string]string{"smart": "Smart", "order": "In order", "rotate": "Round robin", "usage": "Least used first", "pace": "Pace quotas"}

// tiers are the difficulty tiers, in order, with their names.
var tiers = [][2]string{{"light", "Light tier"}, {"standard", "Standard tier"}, {"heavy", "Heavy tier"}}

var tierName = map[string]string{"light": "Light tier", "standard": "Standard tier", "heavy": "Heavy tier"}

// logRows bounds the routing log shown (the gateway keeps its last ones).
const logRows = 200

type state struct {
	adding bool
	edit   string // the group whose tiers are being edited
	form   tierForm
}

// tierForm is TierEditor's state.
type tierForm struct {
	id    string
	tiers client.Tiers
	err   string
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
		if p.Phone {
			nui.PhoneTitle(c, p, nui.T("Routing & groups"))
		} else {
			nui.PageHead(c, nui.T("Routing & groups"), nui.T("One name for several models; the right one is picked for you"), nil)
		}
		if w == nil {
			nui.Loading(c)
			return
		}
		// On a joined machine the routing is the Hub's; changing it needs
		// full permission there.
		full := w.Hub.Perm == "" || w.Hub.Perm == "full"
		if !full {
			ui.Text(c, nui.T("Changing routing needs full permission on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text3).Margin(0, 0, 12, 0)
		}
		// Failover.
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
					if !full {
						ui.Text(c, nui.T(map[string]string{"on": "On", "quota": "Only when out of quota", "off": "Off"}[mode])).FontSize(nui.FSSm).TextColor(k.Text2)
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
		// Groups.
		ui.Row(c).Margin(4, 0, 8, 0).Children(func() {
			nui.SectLabel(c, nui.T("Groups")).Grow(1)
			if full && !st.adding && nui.Btn(c, nui.T("Difficulty group"), "plus", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.adding, st.edit = true, ""
				st.form = tierForm{}
			}
		})
		if st.adding {
			nui.Card(c).Padding(14, 16).Margin(0, 0, 12, 0).Children(func() {
				ui.Text(c, nui.T("Route by difficulty")).FontWeight(600).TextColor(k.Text)
				ui.Text(c, nui.T("Each request goes to the model you set for how hard it is")).
					FontSize(nui.FSSm).TextColor(k.Text3).Margin(4, 0, 0, 0)
				tierEditor(c, p, st, "", nil, w.Models)
			})
		}
		if len(w.Groups) == 0 {
			if !st.adding {
				nui.Empty(c, nui.T("No groups"), func() {
					ui.Text(c, nui.T("Add one with Difficulty group above")).TextAlign(ui.Center)
				})
			}
		} else {
			nui.CardGrid(c, 290, 0, 12).Margin(0, 0, 22, 0).Children(func() {
				for _, g := range w.Groups {
					groupCard(c.Key(g.ID), p, st, g, w.Models, full)
				}
			})
		}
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

// groupCard is a group: its strategy, its models in order or its tiers.
func groupCard(c *ui.Context, p *nui.Page, st *state, g client.Group, models []client.ModelInfo, full bool) {
	k := nui.Tok(c)
	nui.Card(c).Padding(14, 16).MinWidth(0).Children(func() {
		editing := st.edit == g.ID && !st.adding
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, "group/"+g.ID).Font(nui.Mono).FontWeight(600).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
			name := nui.T("By difficulty")
			if g.Tiers == nil {
				s := strategyName[g.Strategy]
				if s == "" {
					s = g.Strategy
				}
				name = nui.T(s)
			}
			nui.Chip(c, "", name)
			if full && !editing && nui.Btn(c, "", "wrench", nui.BtnGhost, nui.BtnSm).Tooltip(nui.T("Route by difficulty")).Label(nui.T("Route by difficulty")).Clicked() {
				st.edit, st.adding = g.ID, false
				st.form = tierForm{id: g.ID}
				if g.Tiers != nil {
					st.form.tiers = *g.Tiers
				}
			}
		})
		if editing {
			tierEditor(c, p, st, g.ID, g.Tiers, models)
			return
		}
		if g.Tiers != nil {
			ui.Column(c).Gap(4).Margin(10, 0, 0, 0).Children(func() {
				for _, t := range tiers {
					ui.Row(c.Key(t[0])).Gap(4).Children(func() {
						nui.Faint(c, nui.T(t[1])).Width(84).Shrink(0).SingleLine()
						v := *tierRef(g.Tiers, t[0])
						if v == "" {
							v = "—"
						}
						ui.Text(c, v).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0)
					})
				}
			})
		}
		ui.Column(c).Gap(4).Margin(10, 0, 0, 0).Children(func() {
			for i, m := range g.Models {
				ui.Row(c.Key(m)).Gap(4).Children(func() {
					nui.Faint(c, fmt.Sprint(i+1)).Width(14).Shrink(0)
					ui.Text(c, m).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().MinWidth(0)
				})
			}
		})
	})
}

// tierEditor sets where a difficulty-routed group sends each tier; id0 ""
// makes a new group (its name typed).
func tierEditor(c *ui.Context, p *nui.Page, st *state, id0 string, cur *client.Tiers, models []client.ModelInfo) {
	k := nui.Tok(c)
	f := &st.form
	done := func() { st.adding, st.edit = false, ""; st.form = tierForm{} }
	save := func(next *client.Tiers) {
		id := strings.TrimSpace(f.id)
		f.err = ""
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ts, ok := s.(client.TiersSetter)
			if !ok {
				return client.ErrUnsupported
			}
			return ts.SetTiers(ctx, id, next)
		}, done)
	}
	ui.Column(c).Gap(8).Margin(10, 0, 0, 0).Children(func() {
		if id0 == "" {
			nui.TextBox(c, &f.id, "auto").Font(nui.Mono)
		}
		var opts []client.ModelInfo
		for _, m := range models {
			if m.ID != "group/"+strings.TrimSpace(f.id) {
				opts = append(opts, m)
			}
		}
		for _, t := range tiers {
			ui.Row(c.Key(t[0])).Gap(8).Children(func() {
				ui.Text(c, nui.T(t[1])).FontSize(nui.FSSm).TextColor(k.Text).Width(96).Shrink(0).SingleLine()
				nui.ModelPicker(c, tierRef(&f.tiers, t[0]), opts, nui.T("Fall back"), 220).Shrink(1).MinWidth(0)
			})
		}
		if f.err != "" {
			ui.Text(c, f.err).FontSize(nui.FSSm).TextColor(k.Red)
		}
		ui.Row(c).Gap(8).Children(func() {
			ok := strings.TrimSpace(f.id) != "" && (f.tiers.Light != "" || f.tiers.Standard != "" || f.tiers.Heavy != "")
			if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Disabled(!ok).Clicked() && ok {
				t := f.tiers
				save(&t)
			}
			if cur != nil && nui.Btn(c, nui.T("Turn off"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				save(nil)
			}
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				done()
			}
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
						ui.Row(c).Gap(4).MinWidth(0).Children(func() {
							nui.Logo(c, r.Icon, r.Account, 14)
							ui.Text(c, r.Account).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
						})
					})
					row(3, func() {
						why := r.Reason
						if r.TierReason != "" {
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
