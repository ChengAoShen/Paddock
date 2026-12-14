// Package quotas is the native Subscriptions & quotas page (frontend/src/
// pages/quotas.tsx): one pool of subscriptions, coding plans and API keys;
// each card shows its windows, how much is used and when it resets, and
// whether it is resting.
package quotas

import (
	"context"
	"fmt"
	"slices"
	"sort"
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

// filters are the Type dropdown's choices, English.
var filters = [][2]string{
	{"all", "All"}, {"subscription", "Subscriptions"}, {"coding-plan", "Coding plans"}, {"payg", "Pay-as-you-go API"}, {"local", "Local models"},
}

type state struct {
	filter string
	// focus is the account the page was opened on (?account=<id>), marked
	// for a moment; focused is the last one asked for, scrolled to once.
	focus, focused, scrolled string
	// detail is the account whose details float over the page ("": none).
	detail string
	// asked: the Hub was asked for a usage read when the page opened.
	asked bool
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

// askForRead asks the Hub, once per opening of the page, to read every
// account's usage now if what it has is older than its interval; when a
// read begins the page is read again a few seconds later, and once more.
func askForRead(p *nui.Page, st *state) {
	r, ok := p.App.Backend().Source().(client.UsageRefresher)
	if st.asked || !ok {
		return
	}
	st.asked = true
	app := p.App
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		reading, err := r.RefreshUsage(ctx)
		cancel()
		if err != nil || !reading {
			return
		}
		for _, d := range []time.Duration{4 * time.Second, 20 * time.Second} {
			time.AfterFunc(d, func() { app.Update(app.Refresh) })
		}
	}()
}

// highlightFor is how long the account opened by ?account= is marked.
const highlightFor = 1800 * time.Millisecond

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
		askForRead(p, st)
		if q := p.Query("account"); q != "" && q != st.focused {
			st.focus, st.focused, st.scrolled = q, q, ""
			time.AfterFunc(highlightFor, func() {
				p.App.Update(func() {
					if st.focus == q {
						st.focus = ""
					}
				})
			})
		}
		var list []client.Account
		for _, a := range w.Accounts {
			if st.filter == "all" || a.Category == st.filter {
				list = append(list, a)
			}
		}
		// By shape, so the cards of a row are about as tall as each other.
		sort.SliceStable(list, func(i, j int) bool {
			ri, rj := quotaview.PriorityRank(quotaview.Priority(p.App, list[i])), quotaview.PriorityRank(quotaview.Priority(p.App, list[j]))
			if ri != rj {
				return ri < rj // 先用 first, 最后用 last, as just chosen
			}
			return shape(list[i]) < shape(list[j])
		})
		// On a joined machine the pool is the Hub's; changing it needs
		// full permission there.
		hub := w.Source == "hub"
		full := quotaview.CanManage(w)
		signs := w.Source == "live" || hub
		whose := func() {
			// One pool, on the Hub, whichever machine shows it.
			if w.Hub.Name != "" {
				ui.Text(c, nui.T("{0}'s pool, shared by every machine", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text2)
			}
			if !full {
				ui.Text(c, nui.T("Managing subscriptions needs full permission on {0}", w.Hub.Name)).FontSize(nui.FSSm).TextColor(k.Text3)
			}
		}
		// One list: this machine's own logins first (in the pool or not),
		// then the accounts signed in through Paddock and the keys.
		var owns []client.OwnLogin
		if st.filter == "all" || st.filter == "subscription" {
			owns = quotaview.OwnShown(w)
		}
		mine := map[string]bool{}
		for _, o := range owns {
			if a := quotaview.OwnAccount(list, o); a != nil {
				mine[a.ID] = true
			}
		}
		card := func(a client.Account, o *client.OwnLogin) {
			hl := st.focus == a.ID
			scroll := st.focused == a.ID && st.scrolled != a.ID
			if scroll {
				st.scrolled = a.ID
			}
			accountCard(c.Key(a.ID), p, a, o, full, hl, scroll)
		}
		grid := func(fill func()) {
			g := nui.CardGrid(c, 264, 5, 12)
			if p.Phone {
				g.Columns(1)
			}
			g.Children(fill)
		}
		cards := func() {
			others := len(list) - len(mine)
			if len(owns) > 0 {
				groupLabel(c, nui.T("Found on this machine"))
				grid(func() {
					for _, o := range owns {
						if a := quotaview.OwnAccount(list, o); a != nil {
							card(*a, &o)
						} else {
							ownOutCard(c.Key("own-"+o.Provider), p, w, o, full)
						}
					}
				})
				if others > 0 {
					groupLabel(c, nui.T("Added through Paddock"))
				}
			}
			if others > 0 {
				grid(func() {
					for _, a := range list {
						if !mine[a.ID] {
							card(a, nil)
						}
					}
				})
			}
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
			poolStats(c, w, false)
			cards()
			otherMachines(c, p, w, full)
			if full {
				addDialog(c, p, signs)
				quotaview.KeyEditDialog(c, p)
			}
			return
		}
		// The page's head; under it its one row of the filter, the figures
		// and the actions.
		// The head (SPEC §6): the title, how many accounts and whose pool;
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
		}).Shrink(0).MarginBottom(0).Tooltip(nui.T("All your subscriptions and keys in one pool. When one runs out, the next takes over."))
		if full {
			showAdded(p, w)
		}
		controlRow(c, p, w, st)
		summaryCard(c, w)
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
		if len(w.Accounts) == 0 && len(owns) == 0 {
			nui.Empty(c, nui.T("No accounts"), func() {
				ui.Text(c, nui.T("Signed-in subscriptions show up here on their own")).TextAlign(ui.Center)
			})
		} else {
			if full {
				// How the accounts take turns: one tidy block under the control row.
				ui.Column(c).Gap(8).Shrink(0).Children(func() {
					failoverNote(c, p, w)
					orderRow(c, p, w)
				})
			}
			cards()
		}
		otherMachines(c, p, w, full)
		if full {
			addDialog(c, p, signs)
			quotaview.KeyEditDialog(c, p)
		}
		if nui.Can(w, "full") {
			st.external.view(c, p)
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

// controlRow is the line under the head: the pool's figures at the left
// (SPEC §6: accounts · available · resting · tokens today · at API
// prices), the type filter and Refresh at the right end; they wrap when
// narrow.
func controlRow(c *ui.Context, p *nui.Page, w *client.Workspace, st *state) {
	ui.Row(c).Shrink(0).Wrap().AlignItems(ui.Center).Gap(12).Children(func() {
		poolStats(c, w, true)
		ui.Spacer(c)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			var opts []nui.Option
			for _, f := range filters {
				if f[0] == "all" || hasCategory(w, f[0]) {
					opts = append(opts, nui.Option{Value: f[0], Label: nui.T(f[1])})
				}
			}
			nui.Dropdown(c, &st.filter, opts, nui.DropdownOpts{Label: nui.T("Type")})
			refreshBtn(c, p, st)
		})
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

func hasCategory(w *client.Workspace, cat string) bool {
	for _, a := range w.Accounts {
		if a.Category == cat {
			return true
		}
	}
	return false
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

// shape orders the cards: two windows or more, one window, a balance or
// none, then the local ones. A resting account keeps its place.
func shape(a client.Account) int {
	switch {
	case a.Category == "local":
		return 3
	case len(a.Windows) >= 2:
		return 0
	case len(a.Windows) == 1 && a.Windows[0].Kind != "balance":
		return 1
	}
	return 2
}

// strategies are how a subscription's accounts take turns.
var strategies = [][2]string{
	{"", "Smart: the one that resets soonest first"},
	{"order", "In order: the next only when one runs out"},
	{"rotate", "Take turns"},
	{"pace", "Even pace: each lasts until it renews"},
}

// orderW is the width of each account-order control: the longest name
// and choice in Chinese, so the controls line up in columns.
const orderW = 260

// orderRow picks, for each subscription with several accounts, how they
// take turns: one quiet line, "Account order" and a control per
// subscription with its name in it. The controls are one width, so when
// they wrap the second line lines up under the first.
func orderRow(c *ui.Context, p *nui.Page, w *client.Workspace) {
	type prov struct {
		id, label, strategy string
		n                   int
	}
	var list []*prov
	byID := map[string]*prov{}
	for _, a := range w.Accounts {
		pr := byID[a.Provider]
		if pr == nil {
			pr = &prov{id: a.Provider, label: a.Provider, strategy: a.Strategy}
			switch a.Kind {
			case "codex":
				pr.label = "ChatGPT"
			case "claude":
				pr.label = "Claude"
			case "copilot":
				pr.label = "Copilot"
			case "antigravity":
				pr.label = "Antigravity"
			}
			byID[a.Provider] = pr
			list = append(list, pr)
		}
		pr.n++
	}
	list = slices.DeleteFunc(list, func(pr *prov) bool { return pr.n < 2 })
	set, ok := p.App.Backend().Source().(client.StrategySetter)
	if !ok || len(list) == 0 {
		return
	}
	var opts []nui.Option
	for _, s := range strategies {
		opts = append(opts, nui.Option{Value: s[0], Label: nui.T(s[1])})
	}
	k := nui.Tok(c)
	ui.Row(c).Gap(12).AlignItems(ui.Start).Shrink(0).Children(func() {
		ui.Row(c).Height(28).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, nui.T("Account order")).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).SingleLine()
		})
		ui.Row(c).Wrap().Gap(8).Grow(1).MinWidth(0).Children(func() {
			for _, pr := range list {
				v := pr.strategy
				if v == "smart" {
					v = ""
				}
				dd := nui.Dropdown(c.Key("order:"+pr.id), &v, opts, nui.DropdownOpts{Label: pr.label, Placeholder: nui.T("Least used first"), Small: true, Width: orderW})
				dd.MaxWidth(orderW).Justify(ui.Start).Tooltip(nui.T("{0}: {1} accounts take turns", pr.label, pr.n))
				if dd.Changed() {
					id := pr.id
					p.App.Do(func(ctx context.Context, s client.Source) error {
						return set.SetStrategy(ctx, id, v)
					}, nil)
				}
			}
		})
	})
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
