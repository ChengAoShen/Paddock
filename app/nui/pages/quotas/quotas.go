// Package quotas is the native Subscriptions & quotas page (frontend/src/
// pages/quotas.tsx): one pool of subscriptions, coding plans and API keys;
// each card shows its windows, how much is used and when it resets, and
// whether it is resting.
package quotas

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/quotaview"
)

func init() {
	nui.Register(nui.PageDef{Head: "quotas", Title: "Quotas", MaxWidth: wide, PhoneLeadRow: true, View: view})
}

// wide is .page.wide: no bound but the panel's.
const wide = 100000

type state struct {
	filter string
	// focus is the account the page was opened on (?account=<id>), marked
	// for a moment; focused is the last one asked for, scrolled to once.
	focus, focused, scrolled string
	// detail is the account whose details float over the page ("": none).
	detail string
	// reading: the Refresh button's read runs (it spins, and is off).
	reading bool
	// external is Import…'s scan of other tools' setups.
	external externalImportState
}

// refreshNow is the Refresh button: the Hub reads every account's usage
// now, and the page is read again as the answers come.
func refreshNow(p *nui.Page, st *state) {
	r, ok := p.App.Backend().Source().(client.UsageRefresher)
	if st.reading {
		return
	}
	app := p.App
	if !ok {
		app.Refresh() // the sample, an older Hub: what it has, again
		return
	}
	st.reading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err := r.RefreshUsageNow(ctx)
		cancel()
		app.Update(func() {
			if err != nil {
				st.reading = false
				app.Toast(nui.ErrText(err))
				return
			}
			app.Refresh()
		})
		for _, d := range []time.Duration{3 * time.Second, 8 * time.Second, 20 * time.Second} {
			time.AfterFunc(d, func() { app.Update(app.Refresh) })
		}
		time.AfterFunc(8*time.Second, func() { app.Update(func() { st.reading = false }) })
	}()
}

// refreshBtn draws the Refresh button; it spins while a read runs.
func refreshBtn(c *ui.Context, p *nui.Page, st *state) {
	b := nui.Btn(c, nui.T("Refresh"), "sync", nui.BtnDefault, nui.BtnMd).Shrink(0).Disabled(st.reading).
		Tooltip(nui.T("Read every account's usage again now"))
	if st.reading {
		b.Label(nui.T("Reading usage…"))
	}
	if b.Clicked() && !st.reading {
		refreshNow(p, st)
	}
}

// highlightFor is how long the account opened by ?account= is marked.
const highlightFor = 1800 * time.Millisecond

// highlightTimer starts the wait before the mark goes (a test holds it).
var highlightTimer = time.AfterFunc

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	root := ui.Column(c).Gap(16)
	if p.Phone {
		root.Gap(12)
	}
	st := accountsState(p)
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		nui.WatchUsage(c, p.App) // read every 5 minutes while on screen; at once when old
		if q := p.Query("account"); q != "" && q != st.focused {
			st.focus, st.focused, st.scrolled = q, q, ""
			highlightTimer(highlightFor, func() {
				p.App.Update(func() {
					if st.focus == q {
						st.focus = ""
					}
				})
			})
		}
		// On a joined machine the pool is the Hub's; changing it needs
		// full permission there.
		hub := w.Source == "hub"
		full := quotaview.CanManage(w)
		signs := w.Source == "live" || hub
		whose := func() {
			// One list, on the Hub, whichever machine shows it.
			if w.Hub.Name != "" {
				ui.Text(c, nui.T("{0}'s pool, shared by every machine", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text2)
			}
			if !full {
				ui.Text(c, nui.T("Managing subscriptions needs full permission on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text3)
			}
		}
		// The four sections, all open (0.0.22): the accounts and their
		// usage, how one is chosen, borrowing another vendor's model
		// through the gateway, and where requests go.
		sections := func() {
			section(c, p, "① "+nui.T("Accounts and usage"), "", func() {
				poolStats(c, w, !p.Phone)
				ui.Spacer(c)
				if !p.Phone {
					refreshBtn(c, p, st)
				}
			})
			accountsSection(c, p, w, st, full)
			otherMachines(c, p, w, full)
			section(c, p, "② "+nui.T("How accounts are chosen"), nui.T("For your own conversations, direct, and for those through the gateway alike"), nil)
			strategySection(c, p, w, full)
			section(c, p, "③ "+nui.T("Borrowing across vendors"),
				nui.T("A conversation that picks another vendor's model, or an automatic group, goes through the gateway, on the same accounts"),
				func() {
					ui.Spacer(c)
					nui.Part(c, p, w, "routing.borrowing.menu")
				})
			nui.Part(c, p, w, "routing.borrowing")
			section(c, p, "④ "+nui.T("Where requests go"), nui.T("Conversation → model → account; direct conversations go straight to their account"), nil)
			nui.Part(c, p, w, "routing.flow")
		}
		if p.Phone {
			// Adding is a button of the page's first row, beside its own title
			// where it shows one (not of the system's bar: see the Board).
			// The sheet shows over the page: it is no page of the stack to go
			// back from.
			phoneHead(c, p, w, st)
			whose()
			if full {
				showAdded(p, w)
			}
			sections()
			if full {
				addDialog(c, p, signs)
				quotaview.KeyEditDialog(c, p)
			}
			return
		}
		// The head (SPEC §6): the title, how many accounts and whose;
		// Import… and Add subscription at its end.
		sub := func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, nui.T("{0} subscription accounts", len(w.Accounts))).TextColor(k.Text2)
				whose()
			})
		}
		nui.PageHeadBy(c, nui.T("Quotas"), sub, func() {
			st.external.button(c, p, w)
			if full && nui.Btn(c, nui.T("Add subscription"), "plus", nui.BtnPrimary, nui.BtnMd).Shrink(0).Clicked() {
				p.Go(p.Route.Path() + "?add=1")
			}
		}).Shrink(0).MarginBottom(0).Tooltip(nui.T("Every account in one list: your own conversations use them direct, and the gateway borrows them for other vendors' models"))
		if full {
			showAdded(p, w)
		}
		var notes []string
		for _, n := range w.Notices {
			if strings.Contains(strings.ToLower(n), "gateway") {
				notes = append(notes, n)
			}
		}
		if len(notes) > 0 {
			ui.Column(c).Gap(4).Children(func() {
				for _, n := range notes {
					nui.Notice(c.Key(n), n)
				}
			})
		}
		sections()
		if full {
			addDialog(c, p, signs)
			quotaview.KeyEditDialog(c, p)
		}
		if nui.Can(w, "full") {
			st.external.view(c, p)
		}
	})
}

// section is one of the page's four sections' heading: its title, a
// line under it, and what goes at its end (right).
func section(c *ui.Context, p *nui.Page, title, line string, right func()) {
	k := nui.Tok(c)
	ui.Column(c).Gap(2).Shrink(0).Margin(10, 0, 0, 0).Children(func() {
		ui.Row(c).Gap(12).Wrap().AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).SingleLine()
			if right != nil {
				right()
			}
		})
		if line != "" {
			ui.Text(c, line).FontSize(nui.FSXs).TextColor(k.Text3)
		}
	})
}

// accountsState is the page's state.
func accountsState(p *nui.Page) *state {
	return nui.StateOf(p.App, "pages.quotas.accounts", func() *state { return &state{filter: "all"} })
}

// phoneHead: adding is a button of the page's first row, beside its own
// title (not of the system's bar: see the Board). The sheet shows over the
// page: it is no page of the stack to go back from.
func phoneHead(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	ui.Row(c).Gap(8).Children(func() {
		nui.LeadChip(c, p)
		nui.PhoneTitle(c, p, nui.T("Quotas"))
		ui.Spacer(c)
		if nui.IconBtn(c, "sync", nui.T("Refresh"), 16).Size(30, 30).Disabled(st.reading).Clicked() && !st.reading {
			refreshNow(p, st)
		}
		if quotaview.CanManage(w) && nui.Btn(c, nui.T("Add"), "plus", nui.BtnPrimary, nui.BtnSm).Label(nui.T("Add subscription")).Clicked() {
			p.Replace(p.Route.Path() + "?add=1")
		}
	})
}

// poolStats is the pool's figures in a line: how many accounts, how many
// available and resting, today's tokens and, pay, what they come to at
// API prices (a subscription's are not billed so: not "pay-as-you-go").
func poolStats(c *ui.Context, w *client.Workspace, pay bool) {
	k := nui.Tok(c)
	rest, toks := 0, int64(0)
	for _, a := range w.Accounts {
		if quotaview.Resting(a) {
			rest++
		}
		toks += a.TokensIn + a.TokensOut
	}
	ui.Row(c).Gap(18).Wrap().MinWidth(0).Children(func() {
		stat(c, fmt.Sprint(len(w.Accounts)), nui.T("Accounts"), ui.Color{})
		stat(c, fmt.Sprint(len(w.Accounts)-rest), nui.T("Available"), ui.Color{})
		var col ui.Color
		if rest > 0 {
			col = k.OrangeFG
		}
		stat(c, fmt.Sprint(rest), nui.T("Resting"), col)
		stat(c, quotaview.Tokens(toks), nui.T("Tokens today"), ui.Color{})
		if pay && (w.CostUSD > 0 || w.CostCNY > 0) {
			stat(c, quotaview.Money(w.CostUSD, w.CostCNY), nui.T("At API prices"), ui.Color{})
		}
	})
}

// stat is one of the pool's figures: the value and its label, in a line.
func stat(c *ui.Context, v, label string, color ui.Color) {
	k := nui.Tok(c)
	if color.A == 0 {
		color = k.Text
	}
	ui.Row(c.Key(label)).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
		ui.Text(c, v).FontSize(nui.FSSm).Bold().TextColor(color).SingleLine()
		ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
	})
}

// accountCard is one account of the pool (.card, SPEC §6): its logo,
// name, plan and state; its 5-hour and weekly windows side by side; what
// it served today. Clicking it opens its details over the page
// (accountDetail): a popover by the card, a sheet on a phone. Nothing
// unfolds in the grid. own is this machine's own login it is signed in
// at; mark and scroll: opened from the flow (?account=).
func accountCard(c *ui.Context, p *nui.Page, a client.Account, own *client.OwnLogin, full, mark, scroll bool) {
	k := nui.Tok(c)
	st := accountsState(p)
	ed, canEdit := p.App.Backend().Source().(client.QuotaRoutingAPI)
	canEdit = canEdit && full && (a.Editable || a.Removable)
	rest := quotaview.Resting(a)
	title := a.Label
	if a.Kind == client.KindLAN { // another machine's pool, borrowed
		title = nui.T("From {0}", a.Label)
	}
	card := kit.CardButton(c).LineHeight(1.4)
	if mark {
		card.Border(2, k.Accent)
	}
	if scroll {
		card.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
	}
	if canEdit {
		card.PopoverMenu(quotaview.Menu(p, a, ed), nui.ContextLook(c)) // right-click: the detail's "⋯" menu
	}
	if card.Clicked() {
		if st.detail == a.ID {
			st.detail = ""
		} else {
			st.detail = a.ID
		}
	}
	card.Children(func() {
		kit.Row(c).Gap(10).Children(func() {
			kit.Avatar(c, a.Icon, a.Provider, 30)
			// The plan's chip goes on the source's line: beside the name it
			// left four cards in a row "Cla…" and "O…".
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).Gap(2).LineHeight(1.25).Children(func() {
				ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Tooltip(strings.TrimSpace(title + "  " + a.Mask))
				kit.Row(c).Gap(6).Children(func() {
					ui.Text(c, quotaview.Source(p.Workspace(), a)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1).MinWidth(0)
					if a.Plan != "" {
						kit.Chip(c, a.Plan).Shrink(0)
					}
				})
			})
			pill, ps := cardState(a)
			kit.Pill(c, pill, ps)
		})
		windowsRow(c, a)
		var foot []string
		if a.Requests > 0 {
			foot = append(foot, nui.T("{0} requests today", a.Requests))
		}
		switch n := len(a.Sessions); {
		case n == 1:
			foot = append(foot, nui.T("1 conversation on it now"))
		case n > 1:
			foot = append(foot, nui.T("{0} conversations on it now", n))
		}
		// Why it rests; an error's words are in its details (usageNote).
		if rest && a.RestWhy != "" {
			ui.Text(c, quotaview.RestReason(a.RestWhy)).FontSize(nui.FSXs).TextColor(k.OrangeFG).SingleLine()
		}
		if len(foot) > 0 {
			// The foot (.card's last row): over a hairline, what it served.
			ui.Box(c).Height(0.5).Background(k.Hairline).Shrink(0)
			kit.Row(c).Children(func() {
				if r := quotaview.RenewText(a); r != "" {
					ui.Text(c, nui.T("Renews")).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
					ui.Text(c, r).FontSize(nui.FSXs).TextColor(k.Text).Shrink(0)
				}
				ui.Spacer(c)
				ui.Text(c, strings.Join(foot, " · ")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(quotaview.UsageTip(a))
			})
		}
	})
	open := st.detail == a.ID
	if !open {
		return
	}
	body := func() { quotaview.Detail(c, p, p.Workspace(), a) }
	if p.Phone {
		kit.Sheet(c, &open, title, body, nil)
	} else {
		kit.Popover(c, card, &open, kit.PopoverOpts{Width: 380}, body)
	}
	if !open && st.detail == a.ID {
		st.detail = ""
	}
}

// windowsRow is the card's two windows side by side: 5 hours and the
// week (the first two it has), each its bar, what is left and when it
// resets; a balance, or a line saying there is no reading.
func windowsRow(c *ui.Context, a client.Account) {
	k := nui.Tok(c)
	now := time.Now()
	ws := cardWindows(a, now)
	if len(ws) == 0 {
		s := nui.T("No quota reading")
		for _, q := range a.Windows {
			if q.Kind == "balance" {
				s = nui.QuotaLine(client.Account{Windows: []client.QuotaWindow{q}}) // "Balance $12.30"
			}
		}
		ui.Text(c, s).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		return
	}
	ui.Row(c).Gap(14).AlignItems(ui.Start).Children(func() {
		for i, q := range ws {
			left := max(0, 100-int(q.UsedPercent+0.5))
			reset := nui.ResetText(q.ResetAt)
			if left == 0 && quotaview.Resting(a) {
				reset = nui.RecoverText(a.RestUntil) // when the account serves again, not the window's reset
			}
			kit.QuotaLine(c.Key(i), cardWindowName(q), left, reset).Grow(1).Basis(0)
		}
	})
}

// cardWindows are the windows a card shows: its 5-hour and weekly ones
// first, then the others, two at most; no balance.
func cardWindows(a client.Account, now time.Time) []client.QuotaWindow {
	var out []client.QuotaWindow
	for _, pass := range []func(client.QuotaWindow) bool{
		func(q client.QuotaWindow) bool { return q.Kind == "5h" && q.Scope == "" },
		func(q client.QuotaWindow) bool { return q.Kind == "week" && q.Scope == "" },
		func(client.QuotaWindow) bool { return true },
	} {
		for _, q := range a.Windows {
			q = q.Current(now)
			if q.Kind == "balance" || !pass(q) || slices.ContainsFunc(out, func(o client.QuotaWindow) bool { return o.Kind == q.Kind && o.Scope == q.Scope }) {
				continue
			}
			out = append(out, q)
		}
	}
	return out[:min(2, len(out))]
}

// failoverNote shows only when switching to the next account on a failure
// was narrowed or turned off (a setting the Routing page had; the order
// above is the one place for how accounts take turns now): what it is,
// and a button back to the default.
func failoverNote(c *ui.Context, p *nui.Page, w *client.Workspace) {
	text := ""
	switch w.Failover {
	case "off":
		text = nui.T("Switching to the next account when one fails is off.")
	case "quota":
		text = nui.T("The next account is used only when one is out of quota, not on other failures.")
	default:
		return
	}
	k := nui.Tok(c)
	ui.Row(c).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.OrangeFG).MinWidth(0)
		if nui.Btn(c, nui.T("Switch on any failure"), "", nui.BtnDefault, nui.BtnSm).Shrink(0).Clicked() {
			p.App.Do(func(ctx context.Context, s client.Source) error {
				fs, ok := s.(client.FailoverSetter)
				if !ok {
					return client.ErrUnsupported
				}
				return fs.SetFailover(ctx, "on")
			}, nil)
		}
	})
}
