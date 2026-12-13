// Package quotas is the native Subscriptions & quotas page (frontend/src/
// pages/quotas.tsx): one pool of subscriptions, coding plans and API keys;
// each card shows its windows, how much is used and when it resets, and
// whether it is resting.
package quotas

import (
	"cmp"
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
)

func init() {
	nui.Register(nui.PageDef{Head: "quotas", Title: "Subscriptions", MaxWidth: wide, PhoneLeadRow: true, View: view})
}

// wide is .page.wide: no bound but the panel's.
const wide = 100000

// filters are the Type dropdown's choices, English.
var filters = [][2]string{
	{"all", "All"}, {"subscription", "Subscriptions"}, {"coding-plan", "Coding plans"}, {"payg", "Pay-as-you-go API"}, {"local", "Local models"},
}

var catName = map[string]string{"subscription": "Subscription", "coding-plan": "Coding plan", "payg": "Pay-as-you-go", "local": "Local"}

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

func resting(a client.Account) bool { return !a.RestUntil.IsZero() && a.RestUntil.After(time.Now()) }

func view(c *ui.Context, p *nui.Page) { accounts(c, p, false) }

// Accounts renders the subscription controls and cards on the routing page.
func Accounts(c *ui.Context, p *nui.Page) { accounts(c, p, true) }

func accounts(c *ui.Context, p *nui.Page, embedded bool) {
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
		sort.SliceStable(list, func(i, j int) bool { return shape(list[i]) < shape(list[j]) })
		// On a joined machine the pool is the Hub's; changing it needs
		// full permission there.
		hub := w.Source == "hub"
		full := canManage(w)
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
			owns = ownShown(w)
		}
		mine := map[string]bool{}
		for _, o := range owns {
			if a := ownAccount(list, o); a != nil {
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
						if a := ownAccount(list, o); a != nil {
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
			if !embedded {
				phoneHead(c, p, w, st, false)
			}
			whose()
			if full {
				showAdded(p, w)
			}
			poolStats(c, w, false)
			cards()
			otherMachines(c, p, w, full)
			if full {
				addDialog(c, p, signs)
				keyEditDialog(c, p)
			}
			return
		}
		// The page's head; under it its one row of the filter, the figures
		// and the actions. Embedded in Quotas & Routing that row is the
		// routing page's (FilterRow) and this section starts at whose pool.
		if embedded {
			ui.Column(c).Children(whose)
		} else {
			nui.PageHeadBy(c, nui.T("Subscriptions"), func() { ui.Column(c).Children(whose) }, nil).
				Shrink(0).MarginBottom(0).Tooltip(nui.T("All your subscriptions and keys in one pool. When one runs out, the next takes over."))
		}
		if full {
			showAdded(p, w)
		}
		if !embedded {
			controlRow(c, p, w, st, full)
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
			keyEditDialog(c, p)
		}
	})
}

// accountsState is the subscriptions' state, the page's and the routing
// page's alike.
func accountsState(p *nui.Page) *state {
	return nui.StateOf(p.App, "pages.quotas.accounts", func() *state { return &state{filter: "all"} })
}

// FilterRow is the routing page's one row of filter, figures and
// actions: the account type, the pool's figures, Refresh and Add.
func FilterRow(c *ui.Context, p *nui.Page) {
	if w := p.Workspace(); w != nil {
		controlRow(c, p, w, accountsState(p), canManage(w))
	}
}

// PhoneHead is the phone's first row of Quotas & Routing: its title,
// Refresh and Add.
func PhoneHead(c *ui.Context, p *nui.Page) {
	if w := p.Workspace(); w != nil {
		phoneHead(c, p, w, accountsState(p), true)
	}
}

// phoneHead: adding is a button of the page's first row, beside its own
// title (not of the system's bar: see the Board). The sheet shows over the
// page: it is no page of the stack to go back from.
func phoneHead(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, embedded bool) {
	ui.Row(c).Gap(8).Children(func() {
		nui.LeadChip(c, p)
		title := "Subscriptions"
		if embedded {
			title = "Quotas & Routing"
		}
		nui.PhoneTitle(c, p, nui.T(title))
		ui.Spacer(c)
		if nui.IconBtn(c, "sync", nui.T("Refresh"), 16).Size(30, 30).Disabled(st.reading).Clicked() && !st.reading {
			refreshNow(p, st)
		}
		if canManage(w) && nui.Btn(c, nui.T("Add"), "plus", nui.BtnPrimary, nui.BtnSm).Label(nui.T("Add subscription")).Clicked() {
			p.Replace(p.Route.Path() + "?add=1")
		}
	})
}

// controlRow is the one row of the filter, the pool's figures and the
// actions: the type at the left, Refresh and Add at the right end. Too
// narrow for all, the figures go first.
func controlRow(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, full bool) {
	row := ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(12)
	wide := nui.Room(row, "quotas.controls", 0) >= statsMinRoom
	row.Children(func() {
		var opts []nui.Option
		for _, f := range filters {
			if f[0] == "all" || hasCategory(w, f[0]) {
				opts = append(opts, nui.Option{Value: f[0], Label: nui.T(f[1])})
			}
		}
		nui.Dropdown(c, &st.filter, opts, nui.DropdownOpts{Label: nui.T("Type")})
		if wide {
			poolStats(c, w, true)
		}
		ui.Spacer(c)
		refreshBtn(c, p, st)
		if full && nui.Btn(c, nui.T("Add subscription"), "plus", nui.BtnPrimary, nui.BtnMd).Shrink(0).Clicked() {
			p.Go(p.Route.Path() + "?add=1")
		}
	})
}

// statsMinRoom is the least row the figures share with the filter and
// the buttons.
const statsMinRoom = 860

// poolStats is the pool's figures in a line: how many accounts, how many
// available and resting, today's tokens and, pay, what they come to at
// API prices (a subscription's are not billed so: not "pay-as-you-go").
func poolStats(c *ui.Context, w *client.Workspace, pay bool) {
	k := nui.Tok(c)
	rest, toks := 0, int64(0)
	for _, a := range w.Accounts {
		if resting(a) {
			rest++
		}
		toks += a.TokensIn + a.TokensOut
	}
	ui.Row(c).Gap(14).Wrap().MinWidth(0).Children(func() {
		stat(c, fmt.Sprint(len(w.Accounts)), nui.T("Accounts"), ui.Color{})
		stat(c, fmt.Sprint(len(w.Accounts)-rest), nui.T("Available"), ui.Color{})
		var col ui.Color
		if rest > 0 {
			col = k.OrangeFG
		}
		stat(c, fmt.Sprint(rest), nui.T("Resting"), col)
		stat(c, tokens(toks), nui.T("Tokens today"), ui.Color{})
		if pay && (w.CostUSD > 0 || w.CostCNY > 0) {
			stat(c, money(w.CostUSD, w.CostCNY), nui.T("At API prices"), ui.Color{})
		}
	})
}

// signedOn is the machine an account was signed in on: the one its
// sign-in was copied from, else the Hub; "" for what is no sign-in (an
// API key).
func signedOn(w *client.Workspace, a client.Account) string {
	if a.Key == "" || w == nil {
		return ""
	}
	if a.Machine != "" {
		return a.Machine
	}
	return w.Hub.Name
}

// canManage: this device may change the pool (full permission on the
// Hub; this machine's own pool always).
func canManage(w *client.Workspace) bool {
	return w.Hub.Perm == "" || w.Hub.Perm == "full"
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
	rest := resting(a)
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
		card.PopoverMenu(cardMenu(p, a, ed), nui.ContextLook(c)) // right-click: the detail's "⋯" menu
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
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).LineHeight(1.25).Children(func() {
				ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Tooltip(strings.TrimSpace(title + "  " + a.Mask))
				ui.Text(c, source(p.Workspace(), a)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			})
			if a.Plan != "" {
				kit.Chip(c, a.Plan)
			}
			switch {
			case rest:
				kit.Pill(c, nui.T("Resting"), kit.Wait)
			case a.Error != "":
				kit.Pill(c, nui.T("Error"), kit.Err)
			default:
				kit.Pill(c, nui.T("Available"), kit.Run)
			}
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
			ui.Text(c, restReason(a.RestWhy)).FontSize(nui.FSXs).TextColor(k.OrangeFG).SingleLine()
		}
		if len(foot) > 0 {
			ui.Text(c, strings.Join(foot, " · ")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		}
	})
	open := st.detail == a.ID
	if !open {
		return
	}
	body := func() { accountDetail(c, p, p.Workspace(), a, own, full) }
	if p.Phone {
		kit.Sheet(c, &open, title, body, nil)
	} else {
		kit.Popover(c, card, &open, kit.PopoverOpts{Width: 380}, body)
	}
	if !open && st.detail == a.ID {
		st.detail = ""
	}
}

// source is where an account comes from, under its name: its vendor and
// the machine it was signed in on.
func source(w *client.Workspace, a client.Account) string {
	if a.Kind == client.KindLAN {
		return nui.T("Another machine's pool, on the local network")
	}
	s := cmp.Or(nui.VendorName(a.Kind, ""), a.Provider)
	if m := signedOn(w, a); m != "" {
		s += " · " + nui.T("Signed in on {0}", m)
	}
	return s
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
			kit.QuotaLine(c.Key(i), nui.QuotaWindowName(q), left, nui.ResetText(q.ResetAt)).Grow(1).Basis(0)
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

// cardMenu is an account's "⋯" menu: change its key, remove it, sign out.
func cardMenu(p *nui.Page, a client.Account, ed client.QuotaRoutingAPI) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		if a.Editable {
			if m.Item(nui.T("Change key…")).Chosen() {
				*keyEditOf(p.App) = keyEdit{open: true, provider: a.Provider, label: a.Label}
			}
			if m.Item(nui.T("Remove from the pool")).Chosen() {
				prov := a.Provider
				p.App.Do(func(ctx context.Context, _ client.Source) error { return ed.RemoveProvider(ctx, prov) }, nil)
			}
		}
		if a.Removable {
			if m.Item(nui.T("Sign out and remove")).Chosen() {
				prov, acct := a.Provider, strings.TrimPrefix(a.ID, a.Provider+"/")
				p.App.Do(func(ctx context.Context, _ client.Source) error { return ed.RemoveAccount(ctx, prov, acct) }, nil)
			}
		}
	}
}

// AccountDetail is an account's details, as its card's popover shows
// them: the routing page's account boxes open the same.
func AccountDetail(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) {
	for _, login := range ownShown(w) {
		if ownAccount([]client.Account{a}, login) != nil {
			accountDetail(c, p, w, a, &login, canManage(w))
			return
		}
	}
	accountDetail(c, p, w, a, nil, canManage(w))
}

// accountDetail is what an account's popover shows: its name and menu;
// whether it is in the pool (this machine's own login); every window with
// its bar and reset; credits, why it rests, how fresh the reading is;
// signing in again; its attributes as chips (cost tier and the rest).
func accountDetail(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account, own *client.OwnLogin, full bool) {
	k := nui.Tok(c)
	ed, canEdit := p.App.Backend().Source().(client.QuotaRoutingAPI)
	canEdit = canEdit && full && (a.Editable || a.Removable)
	rest := resting(a)
	ui.Column(c).Gap(10).MinWidth(0).LineHeight(1.4).Children(func() {
		kit.Row(c).Gap(10).Children(func() {
			kit.Avatar(c, a.Icon, a.Provider, 30)
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).LineHeight(1.25).Children(func() {
				title := a.Label
				if a.Kind == client.KindLAN {
					title = nui.T("From {0}", a.Label)
				}
				ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).SingleLine().Tooltip(strings.TrimSpace(title + "  " + a.Mask))
				if sub := cmp.Or(a.Plan, source(w, a)); sub != "" {
					ui.Text(c, sub).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
				}
			})
			if canEdit {
				nui.IconBtn(c, "more", nui.T("More"), 14).PopoverMenuButton(cardMenu(p, a, ed), cardMenuLook(c))
			}
		})
		if own != nil {
			ownSwitch(c, p, w, *own, full)
		}
		if n := len(a.Sessions); n > 0 {
			on := nui.T("{0} conversations on it now", n)
			if n == 1 {
				on = nui.T("1 conversation on it now")
			}
			ui.Text(c, on).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Tooltip(sessionsTip(w, a.Sessions))
		}
		if a.Requests > 0 {
			ui.Text(c, nui.T("{0} requests today", a.Requests)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(usageTip(a))
		}
		nui.QuotaBarsWith(c, a, nui.QuotaBarsOpts{Color: vendorColor(a.Icon, k.Accent), Rest: rest})
		if s := nui.CreditsText(a.Credits); s != "" {
			tip := nui.T("With no credits left, a used-up window rests the account until it renews.")
			col := k.Text3
			if a.OnCredits() {
				tip = nui.T("Once a window is used up, ChatGPT spends these credits and Paddock keeps using the account.")
				col = k.Text2
			}
			ui.Text(c, s).FontSize(nui.FSXs).TextColor(col).SingleLine().Tooltip(tip)
		}
		if rest && a.RestWhy != "" {
			ui.Text(c, restReason(a.RestWhy)).FontSize(nui.FSXs).TextColor(k.OrangeFG)
		}
		if line, raw := usageNote(w, a); line != "" {
			col := k.Text3
			if a.Error != "" {
				col = k.RedFG
			}
			note := ui.Text(c, line).FontSize(nui.FSXs).TextColor(col)
			if raw != "" {
				note.Tooltip(raw)
			}
		}
		if full && signInExpired(a) {
			if nui.Btn(c, nui.T("Sign in again"), "person.crop.circle", nui.BtnDefault, nui.BtnSm).AlignSelf(ui.Start).Clicked() {
				signInAgain(p)
			}
		}
		accountChips(c, p, a)
	})
}

// accountChips is a card's bottom row: its category, cost tier, weekly
// protection, off-peak discount, 1M context, fast mode, this machine's
// login and the machine it was signed in on. How Paddock ran Claude Code
// last (interactive or -p) is its own business: the log has it.
func accountChips(c *ui.Context, p *nui.Page, a client.Account) {
	ui.Row(c).Wrap().Gap(6).Children(func() {
		cat := catName[a.Category]
		if cat == "" {
			cat = a.Category
		}
		chip(c, nui.T(cat))
		if a.CostTier != "" {
			chip(c, nui.T("Cost tier · {0}", cmp.Or(a.TierLabel, a.CostTier))).Tooltip(a.TierReason)
		}
		if a.LongWindowProtected {
			chip(c, nui.T("Weekly quota protected"))
		}
		if a.OffPeak {
			chip(c, nui.T("Off-peak discount"))
		}
		if tip := longTip(a); tip != "" {
			chip(c, nui.T("1M context")).Tooltip(tip)
		}
		if len(a.Fast) > 0 {
			tip := nui.T("Fast mode for {0}", strings.Join(a.Fast, ", "))
			if a.FastNote != "" {
				tip += " (" + nui.T(a.FastNote) + ")"
			}
			chip(c, nui.T("Fast mode")).Tooltip(tip)
		}
		if a.Own {
			ownChip(c, a)
		}
		if m := signedOn(p.Workspace(), a); m != "" {
			chip(c, m).Tooltip(nui.T("Signed in on {0}", m))
		}
	})
}

// usageTip is an account's tokens and cost today, for its requests line.
func usageTip(a client.Account) string {
	var parts []string
	if t := a.TokensIn + a.TokensOut; t > 0 {
		parts = append(parts, nui.T("{0} tokens", tokens(t)))
	}
	if a.CostUSD > 0 || a.CostCNY > 0 {
		parts = append(parts, nui.T("{0} at API prices", money(a.CostUSD, a.CostCNY)))
	}
	return strings.Join(parts, " · ")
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

// cardMenuLook is the card's "⋯" menu: the app's menu glass, lined up
// with the button's end so it opens over its own card.
func cardMenuLook(c *ui.Context) ui.PopoverMenuButtonOptions {
	return nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}

// restReason is why an account rests, as the pool says it (its failure
// kinds); a reason it does not know is shown as it came.
func restReason(why string) string {
	switch why {
	case "rate":
		return nui.T("Rate limited")
	case "quota", "weekly limit reached":
		return nui.T("Quota used up")
	case "credit":
		return nui.T("Out of credit")
	case "auth":
		return nui.T("Sign-in refused")
	case "server":
		return nui.T("The provider is failing")
	}
	return nui.T(why)
}

// sessionsTip names the sessions on an account now, by their agent and
// name, one a line.
func sessionsTip(w *client.Workspace, ids []string) string {
	var lines []string
	for _, id := range ids {
		name := id
		if w != nil && w.Secretary != nil && w.Secretary.Session == id {
			name = nui.T("Secretary Bot") // in no list of agents
		}
		if w != nil {
			for _, ag := range w.Agents {
				if ag.ID == id {
					name = ag.ProgramName + " · " + ag.Name
				}
			}
		}
		lines = append(lines, name)
	}
	return strings.Join(lines, "\n")
}

// longTip says which models' 1M context the plan has: included, or on
// usage credits (which Paddock does not spend unasked); "" for none.
func longTip(a client.Account) string {
	var parts []string
	if len(a.Long) > 0 {
		parts = append(parts, nui.T("Included for {0}", strings.Join(a.Long, ", ")))
	}
	if len(a.LongCredits) > 0 {
		parts = append(parts, nui.T("Usage credits only for {0}, so the pool uses the standard window", strings.Join(a.LongCredits, ", ")))
	}
	return strings.Join(parts, "\n")
}

// chip is one attribute of a card's foot: nui.Chip, keyed by its text.
func chip(c *ui.Context, s string) ui.Element { return nui.Chip(c.Key(s), "", s) }

// ── Formatting (lib.ts) ─────────────────────────────────────

func tokens(n int64) string {
	f := float64(n)
	switch {
	case f >= 1e7:
		return fmt.Sprintf("%.0fM", f/1e6)
	case f >= 1e6:
		return fmt.Sprintf("%.1fM", f/1e6)
	case f >= 1e4:
		return fmt.Sprintf("%.0fk", f/1e3)
	case f >= 1e3:
		return fmt.Sprintf("%.1fk", f/1e3)
	}
	return fmt.Sprint(n)
}

func money(usd, cny float64) string {
	if usd == 0 && cny > 0 {
		return fmt.Sprintf("¥%.2f", cny)
	}
	if usd >= 100 {
		return fmt.Sprintf("$%.0f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

var vendorColors = map[string]string{
	"claude": "#d97757", "claudecode": "#d97757", "anthropic": "#d97757", "openai": "#10a37f", "codex": "#10a37f", "chatgpt": "#10a37f",
	"gemini": "#4c7cf3", "geminicli": "#4c7cf3", "antigravity": "#4c7cf3", "google": "#4c7cf3", "githubcopilot": "#24292f", "copilot": "#24292f",
	"zhipu": "#3859ff", "zai": "#3859ff", "glm": "#3859ff", "minimax": "#e8336e", "hunyuan": "#0052d9", "kimi": "#111111", "moonshot": "#111111",
	"volcengine": "#3c6df0", "doubao": "#3c6df0", "deepseek": "#4d6bfe", "qwen": "#615ced", "bailian": "#615ced", "opencode": "#6e6e73",
	"xai": "#111111", "grok": "#111111", "mistral": "#fa520f", "openrouter": "#6467f2", "ollama": "#111111", "stepfun": "#005aff",
}

func vendorColor(icon string, def ui.Color) ui.Color {
	if h, ok := vendorColors[strings.ToLower(icon)]; ok {
		return ui.Hex(h)
	}
	return def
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

// keyEdit is the Change key sheet, an App's own (keyEditOf).
type keyEdit struct {
	open                 bool
	provider, label, key string
}

func keyEditOf(a *nui.App) *keyEdit {
	return nui.StateOf[keyEdit](a, "quotas.keyEdit", nil)
}

func keyEditDialog(c *ui.Context, p *nui.Page) {
	keyEdit := keyEditOf(p.App)
	if !keyEdit.open {
		return
	}
	ed, ok := p.App.Backend().Source().(client.QuotaRoutingAPI)
	if !ok {
		keyEdit.open = false
		return
	}
	nui.SheetDialog(c, &keyEdit.open, nui.T("Change the key of {0}", keyEdit.label), 440, func() {
		nui.TextBox(c, &keyEdit.key, nui.T("API key")).Password().AutoFocus()
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			keyEdit.open = false
		}
		ok := strings.TrimSpace(keyEdit.key) != ""
		if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
			prov, key := keyEdit.provider, strings.TrimSpace(keyEdit.key)
			keyEdit.open, keyEdit.key = false, "" // the key is the Hub's to keep, not this app's
			p.App.Do(func(ctx context.Context, _ client.Source) error { return ed.SetProviderKey(ctx, prov, key) }, nil)
		}
	}, nui.Busy(strings.TrimSpace(keyEdit.key) != ""))
}

// signInExpired: a Claude account's sign-in ran out and the Hub could not
// renew it (claudebridge.ErrExpired after Renew): it has to be signed in
// again.
func signInExpired(a client.Account) bool {
	return (a.Kind == "claude" || a.Provider == "claude") && strings.Contains(a.Error, "Claude sign-in expired")
}

// signInAgain opens the Subscriptions sign-in for Claude (the add
// sheet, at Sign in with an account), as "Sign in on {Hub}" does.
func signInAgain(p *nui.Page) {
	f := &pageStateOf(p.App).addForm
	resetAdd(p.App)
	f.app, f.vendor, f.way = p.App, "claude", "signin"
	p.Go(p.Route.Path() + "?add=1")
}

// usageNote is a card's line on its usage when the windows alone do not
// say it: why the Hub could not read it (in plain words; raw, the vendor's
// own, for the tooltip), that it is being read (none yet), or how old the
// windows shown are (kept from before the Hub started, or long unread).
// "" when the windows are fresh or the account has none (an API key).
func usageNote(w *client.Workspace, a client.Account) (line, raw string) {
	hub := nui.T("The Hub")
	if w != nil && w.Hub.Name != "" {
		hub = w.Hub.Name
	}
	switch {
	case a.Error != "":
		plain, raw := nui.PlainError(a.Error)
		if raw == "" {
			raw = a.Error
		}
		return nui.T("{0} cannot read this account's usage: {1}", hub, plain), raw
	case a.Kind == client.KindLAN:
		return nui.T("Its subscriptions' usage shows on {0}.", a.Label), ""
	case len(a.Windows) == 0 && a.Category == "subscription":
		return nui.T("{0} is reading this account's usage.", hub), ""
	case a.Stale && !a.Read.IsZero():
		return nui.T("Last read {0}", nui.AgoText(a.Read)), a.Read.Local().Format("2006-01-02 15:04")
	}
	return "", ""
}
