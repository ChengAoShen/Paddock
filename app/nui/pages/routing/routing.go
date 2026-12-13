// Package routing is the native Routing & groups page: where requests
// go (the flow), the groups, the automatic ones first, a dry run of a
// request, when the gateway switches accounts, and its recent decisions.
package routing

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "routing", Title: "Routing", MaxWidth: 100000, PhoneLeadRow: true, View: view})
}

// strategyName are the strategies' names, English.
var strategyName = map[string]string{"": "Smart quota savings", "smart": "Smart quota savings", "order": "Strict order", "rotate": "Round robin", "usage": "Least used first", "pace": "Steady quota usage"}

// tiers are the difficulty tiers, in order, with their names.
var tiers = [][2]string{{"light", "Light tier"}, {"standard", "Standard tier"}, {"heavy", "Heavy tier"}}

var tierName = map[string]string{"light": "Light tier", "standard": "Standard tier", "heavy": "Heavy tier"}

// logRows bounds the routing log shown (the gateway keeps its last ones).
const logRows = 200

type state struct {
	flow     flowState
	ed       *editor // the group being made, edited or pinned
	del      string  // the group whose delete is being confirmed
	delErr   error
	im       importState
	external externalImportState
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
	st := nui.StateOf(p.App, "pages.routing", func() *state { return &state{} })
	w := p.Workspace()
	root.Children(func() {
		more := func() {
			if w != nil {
				st.external.button(c, p, w)
			}
			if w != nil && canEdit(w) {
				moreMenu(c, p, w, &st.im)
			}
		}
		if !p.Phone {
			head := nui.PageHead(c, nui.T("Routing"), nui.T("One name for several models; the right one is picked for you"), more)
			if w != nil && canEdit(w) {
				if fill := portMenu(c, p, &st.im); fill != nil {
					head.PopoverMenu(fill, nui.ContextLook(c)) // right-click: the ⋯ menu
				}
			}
		}
		if w == nil {
			nui.Loading(c)
			return
		}
		if p.Phone {
			ui.Row(c).Gap(8).Children(func() {
				nui.LeadChip(c, p)
				nui.PhoneTitle(c, p, nui.T("Routing"))
			})
		}
		if nui.Can(w, "full") {
			st.external.view(c, p)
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
		// The sections (SPEC §7): where requests go, the groups, the
		// recent requests. The accounts are the Quotas page's.
		if len(w.Accounts) == 0 {
			kit.Card(c).Margin(0, 0, 22, 0).Children(func() {
				ui.Row(c).Wrap().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, nui.T("Add a subscription and requests are routed to it automatically.")).TextColor(k.Text).Grow(1).Basis(240)
					if edit && nui.Btn(c, nui.T("Add subscription"), "plus", nui.BtnPrimary, nui.BtnSm).Clicked() {
						p.Go("/quotas?add=1")
					}
				})
			})
		} else {
			flowView(c, p, w, &st.flow)
		}
		if p.Phone {
			more()
		}
		groupsSection(c, p, w, st, edit)
		recentRequests(c, p, w, st)
	})
}

// sectHead is a section's heading, every section's alike.
func sectHead(c *ui.Context, label string) ui.Element {
	return nui.SectLabel(c, label).Margin(4, 0, 8, 0)
}

// recentRequests is the log (SPEC §7): its head and the table, always
// shown; nothing unfolds in place.
func recentRequests(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	ui.Row(c).Margin(4, 0, 8, 0).Gap(6).AlignItems(ui.Center).Children(func() {
		nui.SectLabel(c, nui.T("Recent requests"))
		if n := min(len(w.RouteLog), logRows); n > 0 {
			nui.Count(c, n)
		}
	})
	if len(w.RouteLog) == 0 {
		nui.Empty(c, nui.T("No routing log"), func() {
			ui.Text(c, nui.T("Requests show here as agents work")).TextAlign(ui.Center)
		})
		return
	}
	routeLog(c, w.RouteLog)
}

// canEdit: this machine is the Hub, or a device with full permission on
// one that has the routing routes. Otherwise the page only shows.
func canEdit(w *client.Workspace) bool {
	return (w.Hub.Perm == "" || w.Hub.Perm == "full") && !w.Hub.OldRouting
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
	cw := nui.Room(card, "log", 0)
	narrow := cw > 0 && cw < 660
	card.Children(func() {
		box := ui.Column(c).MinWidth(0)
		grid := func() ui.Element { return ui.Grid(c).ColumnTracks(cols...).MinWidth(0) }
		if narrow {
			box = nui.ScrollX(c, nil).PaddingBottom(nui.ScrollGutter)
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
								nui.Chip(c, "", nui.T(n)).Tooltip(tierWhy(r))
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
						why := whyInLog(r)
						ui.Text(c, why).TextColor(k.Text2).SingleLine().Tooltip(whyOf(r)).MinWidth(0)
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

// whyText is the gateway's fixed reason for a pick, in the UI language;
// any other text is shown as it came.
func whyText(r string) string {
	var n int
	if _, err := fmt.Sscanf(r, "failover: %d earlier tries failed", &n); err == nil {
		return nui.T("failover: {0} earlier tries failed", n)
	}
	if by, ok := strings.CutPrefix(r, "first by "); ok && by != "" {
		name := strategyName[by]
		if name == "" {
			name = by
		}
		return nui.T("first by {0}", nui.T(name))
	}
	switch r {
	case "session sticky (prompt cache)", "earlier accounts resting or lacking the model":
		return nui.T(r)
	}
	return r
}
