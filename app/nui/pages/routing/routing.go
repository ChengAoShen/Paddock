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

// logPage is how many rows the desktop log shows, and each 显示更多 adds.
const logPage = 50

type state struct {
	flow   flowState
	ed     *editor // the group being made, edited or pinned
	del    string  // the group whose delete is being confirmed
	delErr error
	im     importState
	// rows is how many requests the desktop log shows (0: logPage).
	rows int
	// why is the request whose 为什么走这里 floats by its row ("": none).
	why string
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
			if w != nil && canEdit(w) {
				moreMenu(c, p, w, &st.im)
			}
		}
		if !p.Phone {
			head := nui.PageHeadTip(c, nui.T("Routing"), nui.T("One name for several models; the right one is picked for you"), more)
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
			// The import / export ⋯ on the title's row, not alone under
			// the flow.
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				nui.LeadChip(c, p)
				nui.PhoneTitle(c, p, nui.T("Routing"))
				ui.Spacer(c)
				more()
			})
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
		// The groups and the recent requests side by side (1 : 1.4), one
		// under the other where the page is narrow.
		ui.Row(c).Wrap().Gap(16).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Basis(320).MinWidth(0).Children(func() { groupsSection(c, p, w, st, edit) })
			ui.Column(c).Grow(1.4).Basis(460).MinWidth(0).Children(func() { recentRequests(c, p, w, st) })
		})
	})
}

// sectHead is a section's heading, every section's alike.
func sectHead(c *ui.Context, label string) ui.Element {
	return nui.SectLabel(c, label).Margin(4, 0, 8, 0)
}

// recentRequests is the log (SPEC §7) in its card: time, from, group,
// model, account, tokens. A row's 为什么走这里 floats by it.
func recentRequests(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	k := nui.Tok(c)
	card := kit.Card(c).Gap(4)
	if !p.Phone {
		// A bounded card that scrolls inside, so the page is no longer than
		// the flow and the groups with 200 rows under them.
		_, wh := c.Size()
		card.Height(min(720, max(420, wh*0.7)))
	}
	card.Children(func() {
		kit.Row(c).Children(func() {
			ui.Text(c, nui.T("Recent requests")).FontWeight(600).TextColor(k.Text)
			if n := min(len(w.RouteLog), logRows); n > 0 {
				nui.Faint(c, nui.T("Click a row to see why it went there")).SingleLine().Shrink(1).MinWidth(0)
			}
		})
		if len(w.RouteLog) == 0 {
			nui.Empty(c, nui.T("No routing log"), func() {
				ui.Text(c, nui.T("Requests show here as agents work")).TextAlign(ui.Center)
			})
			return
		}
		if p.Phone {
			routeLog(c, p, w, st, w.RouteLog)
			return
		}
		log := w.RouteLog[:min(len(w.RouteLog), logRows)]
		if st.rows <= 0 {
			st.rows = logPage
		}
		shown := min(st.rows, len(log))
		nui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			routeLog(c, p, w, st, log[:shown])
			if shown < len(log) {
				ui.Row(c).Justify(ui.Center).Padding(8, 0).Children(func() {
					if nui.Btn(c, nui.T("Show more"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
						st.rows = min(shown+logPage, logRows)
					}
				})
			}
		})
	})
}

// canEdit: this machine is the Hub, or a device with full permission on
// one that has the routing routes. Otherwise the page only shows.
func canEdit(w *client.Workspace) bool {
	return (w.Hub.Perm == "" || w.Hub.Perm == "full") && !w.Hub.OldRouting
}

// logCols are the log's columns: a fixed width, or a share of the rest.
var logCols = []struct {
	name  string
	w     float32
	grow  float32
	right bool
}{{"Time", 48, 0, false}, {"Asked by", 0, 1, false}, {"Group", 0, 1, false}, {"Model", 0, 1.2, false}, {"Account", 0, 1, false}, {"Tokens", 88, 0, true}}

// logCell sizes a cell of column i.
func logCell(e ui.Element, i int) ui.Element {
	col := logCols[i]
	if col.w > 0 {
		e.Width(col.w).Shrink(0)
	} else {
		e.Grow(col.grow).Basis(0).MinWidth(0)
	}
	if col.right {
		e.Justify(ui.End)
	}
	return e
}

// routeLog is the table of recent requests; a row clicked says why it
// went where it went (whyPop), by the row.
func routeLog(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, log []client.RouteEntry) {
	k := nui.Tok(c)
	if len(log) > logRows {
		log = log[:logRows]
	}
	if p.Phone {
		// A phone: each request in two lines (who → model; group ·
		// account · tokens) rather than a table scrolled sideways.
		ui.Column(c).MinWidth(0).Children(func() {
			for i, r := range log {
				logRow(c.Key(fmt.Sprint("r", i, r.Time.UnixNano())), p, w, st, r)
			}
		})
		return
	}
	box := ui.Column(c).MinWidth(0)
	cw := nui.Room(box, "log", 0)
	narrow := cw > 0 && cw < 520
	if narrow { // a phone: it scrolls sideways
		box = nui.ScrollX(c, nil).PaddingBottom(nui.ScrollGutter)
	}
	box.Children(func() {
		table := ui.Column(c).MinWidth(0)
		if narrow {
			table.Width(520)
		}
		table.Children(func() {
			ui.Row(c).Padding(6, 8).Gap(10).BorderColor(k.Hairline).BorderWidth(0, 0, 1, 0).Children(func() {
				for i, col := range logCols {
					logCell(ui.Row(c.Key(fmt.Sprint("h", i))), i).Children(func() {
						ui.Text(c, nui.T(col.name)).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).SingleLine()
					})
				}
			})
			for i, r := range log {
				logRow(c.Key(fmt.Sprint("r", i, r.Time.UnixNano())), p, w, st, r)
			}
		})
	})
}

// logKey names a request of the log, kept as new ones come in.
func logKey(r client.RouteEntry) string {
	return fmt.Sprint(r.Time.UnixNano(), "|", r.AccountID, "|", r.Session)
}

// logRow is one request; clicked, its 为什么走这里 floats by it.
func logRow(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, r client.RouteEntry) {
	k := nui.Tok(c)
	key := logKey(r)
	row := ui.ButtonBase(c).Padding(6, 8).Gap(10).Radius(6).Justify(ui.Start).AlignItems(ui.Center).
		Label(nui.T("Why {0} went to {1}", clock(r.Time), r.Account))
	switch {
	case st.why == key:
		row.Background(k.AccentSoft)
	case row.Hovered():
		row.Background(k.Hover)
	}
	if row.Clicked() {
		if st.why == key {
			st.why = ""
		} else {
			st.why = key
		}
	}
	text := func(i int, s string, mono bool, col ui.Color) {
		logCell(ui.Row(c.Key(i)), i).Children(func() {
			t := ui.Text(c, s).FontSize(nui.FSSm).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
			if mono {
				t.Font(nui.Mono)
			}
		})
	}
	if p.Phone {
		row.MinHeight(48).Children(func() { phoneLogRow(c, w, r) })
	} else {
		row.Children(func() { tableLogRow(c, w, r, text) })
	}
	if st.why != key {
		return
	}
	open := true
	body := func() { whyPop(c, p, w, st, r) }
	if p.Phone {
		kit.Sheet(c, &open, nui.T("Why it went here"), body, nil)
	} else {
		kit.Popover(c, row, &open, kit.PopoverOpts{Width: 360}, body)
	}
	if !open && st.why == key {
		st.why = ""
	}
}

// phoneLogRow is a request in a phone's two lines: the time, who asked
// and the model; under them the group, the account and the tokens.
func phoneLogRow(c *ui.Context, w *client.Workspace, r client.RouteEntry) {
	k := nui.Tok(c)
	ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
			ui.Text(c, clock(r.Time)).FontSize(nui.FSSm).TextColor(k.Text3).Shrink(0)
			ui.Text(c, askedBy(w, r.Session)).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text).SingleLine().Shrink(0).MaxWidth(140)
			ui.Text(c, servedModel(r)).FontSize(nui.FSSm).Font(nui.Mono).TextColor(k.Text2).SingleLine().Shrink(1).MinWidth(0)
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			group := "—"
			if r.Group != "" {
				group = "group/" + r.Group
			}
			ui.Text(c, group).FontSize(nui.FSXs).Font(nui.Mono).TextColor(k.Text3).SingleLine().Shrink(1).MinWidth(0)
			nui.Logo(c, r.Icon, r.Account, 12)
			col := k.Text2
			if r.Status >= 300 {
				col = k.RedFG
			}
			ui.Text(c, r.Account).FontSize(nui.FSXs).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
			if r.Tokens > 0 {
				ui.Spacer(c)
				tokensCell(c, ui.Row(c).Gap(4).Shrink(0), r)
			}
		})
	})
}

// tableLogRow is a request as the table's row.
func tableLogRow(c *ui.Context, w *client.Workspace, r client.RouteEntry, text func(int, string, bool, ui.Color)) {
	k := nui.Tok(c)
	{
		text(0, clock(r.Time), false, k.Text2)
		text(1, askedBy(w, r.Session), false, k.Text)
		group := "—"
		if r.Group != "" {
			group = "group/" + r.Group
		}
		text(2, group, true, k.Text2)
		text(3, servedModel(r), false, k.Text)
		logCell(ui.Row(c.Key(4)).Gap(5).AlignItems(ui.Center), 4).Tooltip(r.Mask).Children(func() {
			nui.Logo(c, r.Icon, r.Account, 14)
			col := k.Text
			if r.Status >= 300 {
				col = k.RedFG
			}
			ui.Text(c, r.Account).FontSize(nui.FSSm).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
		})
		if r.Tokens > 0 {
			tokensCell(c, logCell(ui.Row(c.Key(5)).Gap(4).AlignItems(ui.Center), 5), r)
		} else {
			text(5, "—", false, k.Text3)
		}
	}
}

// tokensCell is a request's tokens and how much of its input the prompt
// cache gave ("1.2M 92%"), the whole split in its tooltip (nui.TokensTip,
// as the session's context card and the account's requests line split
// it). A request whose input was mostly written to the cache anew (its
// conversation's cache lost) has its share in orange.
func tokensCell(c *ui.Context, e ui.Element, r client.RouteEntry) {
	k := nui.Tok(c)
	s := r.Split
	if s.In == 0 && s.Out == 0 {
		e.Children(func() {
			ui.Text(c, nui.TokensText(r.Tokens)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		})
		return
	}
	e.Tooltip(nui.TokensTip(s)).Children(func() {
		ui.Text(c, nui.TokensText(r.Tokens)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		if s.In > 0 {
			col := k.Text3
			if cacheMissed(s) {
				col = k.OrangeFG
			}
			ui.Text(c, fmt.Sprintf("%.0f%%", s.Hit)).FontSize(nui.FSXs).TextColor(col).SingleLine()
		}
	})
}

// cacheMissed: over a quarter of the input was written to the cache anew.
func cacheMissed(s client.TokenSplit) bool { return s.In > 0 && s.Write*4 > s.In }

// servedModel is the model that answered r (the one asked when the
// gateway names no other).
func servedModel(r client.RouteEntry) string {
	if r.Upstream != "" {
		return r.Upstream
	}
	return r.Model
}

// askedBy names who sent a request: the conversation's agent, the
// Secretary, another conversation, or something outside Paddock.
func askedBy(w *client.Workspace, session string) string {
	switch {
	case session == "":
		return nui.T("Outside Paddock")
	case w.Secretary != nil && w.Secretary.Session == session:
		return nui.T("Secretary Bot")
	}
	for _, a := range w.Agents {
		if a.ID == session {
			return a.Name
		}
	}
	return nui.T("Another conversation")
}

// whyPop is 为什么走这里: who asked for what, what was picked, the
// router's own reason as it recorded it, and a way to the group.
func whyPop(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, r client.RouteEntry) {
	k := nui.Tok(c)
	ui.Column(c).Gap(6).MinWidth(0).LineHeight(1.5).Children(func() {
		kit.Row(c).Children(func() {
			ui.Text(c, nui.T("Why it went here")).FontWeight(600).TextColor(k.Text).Grow(1).MinWidth(0)
			s := clock(r.Time)
			if r.Tokens > 0 {
				s += " · " + nui.T("{0} tokens", nui.TokensText(r.Tokens))
			}
			nui.Faint(c, s).Shrink(0)
		})
		if r.Split.In > 0 {
			nui.Faint(c, nui.TokensTip(r.Split))
		}
		asked := r.Model
		if r.Group != "" {
			asked = "group/" + r.Group
		}
		ui.Text(c, nui.T("{0} asked for {1}", askedBy(w, r.Session), asked)).FontSize(nui.FSSm).TextColor(k.Text2)
		ui.Text(c, nui.T("Picked {0} · {1}", servedModel(r), r.Account)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
		if why := whyOf(r); why != "" {
			ui.Text(c, why).FontSize(nui.FSSm).TextColor(k.Text2)
		}
		if r.Status >= 300 {
			ui.Text(c, nui.T("It failed: status {0}", r.Status)).FontSize(nui.FSSm).TextColor(k.RedFG)
		}
		if r.Group == "" || !canEdit(w) {
			return
		}
		for _, g := range w.Groups {
			if g.ID == r.Group {
				if nui.Btn(c, nui.T("Open group {0}", "group/"+g.ID), "", nui.BtnDefault, nui.BtnSm).AlignSelf(ui.Start).Clicked() {
					st.why, st.ed = "", editorFor(g, groupMode(g))
				}
			}
		}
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
