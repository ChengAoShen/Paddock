package quotas

import (
	"cmp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/quotaview"
)

// entry is a card of the list: an account of the pool, or (id "") an own
// login of this machine kept out of it.
type entry struct{ id, own string }

// ownsOf are this machine's own logins the filter shows.
func ownsOf(w *client.Workspace, filter string) []client.OwnLogin {
	if filter != "all" && filter != "subscription" {
		return nil
	}
	return quotaview.OwnShown(w)
}

// entries are the list's cards: this machine's own logins first (in the
// pool or not), then the accounts signed in through Paddock and the keys.
func (p *page) entries(w *client.Workspace) (owns, others []entry) {
	filter := p.filter.Get()
	var list []client.Account
	for _, a := range w.Accounts {
		if filter == "all" || a.Category == filter {
			list = append(list, a)
		}
	}
	// 先用 first, 最后用 last, as just chosen; then by shape, so the cards
	// of a row are about as tall as each other.
	slices.SortStableFunc(list, func(a, b client.Account) int {
		rank := func(a client.Account) int { return quotaview.PriorityRank(quotaview.Priority(p.App, a)) }
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(shape(a), shape(b)))
	})
	mine := map[string]bool{}
	for _, o := range ownsOf(w, filter) {
		e := entry{own: o.Provider}
		if a := quotaview.OwnAccount(list, o); a != nil {
			e.id = a.ID
			mine[a.ID] = true
		}
		owns = append(owns, e)
	}
	for _, a := range list {
		if !mine[a.ID] {
			others = append(others, entry{id: a.ID})
		}
	}
	return owns, others
}

// cards is the one list.
func (p *page) cards() {
	owns := nui.PickList(p.Page, func(w *client.Workspace) []entry { l, _ := p.entries(w); return l })
	others := nui.PickList(p.Page, func(w *client.Workspace) []entry { _, l := p.entries(w); return l })
	any := func(l *ui.Memo[[]entry]) func() bool { return func() bool { return len(l.Get()) > 0 } }
	grid := func(list *ui.Memo[[]entry]) {
		g := nui.CardGrid(264, 5, 12, p.Width)
		if p.Phone {
			g.Style(s.Columns(s.Repeat(1, s.Fr(1))))
		}
		g.Children(func() {
			ui.For(list, func(e entry) entry { return e }, func(e entry) {
				if e.id == "" {
					p.ownOutCard(e.own)
				} else {
					p.accountCard(e.id)
				}
			})
		})
	}
	label := func(text string) { nui.SectLabel(text).Style(s.NoShrink(true)) }
	ui.Show(any(owns), func() {
		label(nui.T("Found on this machine"))
		grid(owns)
		ui.Show(any(others), func() { label(nui.T("Added through Paddock")) })
	})
	ui.Show(any(others), func() { grid(others) })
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

// window is a usage window as a card says it.
type window struct {
	name, reset string
	left        int
}

// face is what an account's card says.
type face struct {
	icon, provider, title, mask string
	source, plan, pill          string
	state                       kit.State
	windows                     [2]window // the first two it has
	none                        string    // no window: the balance, or that there is no reading
	why                         string    // why it rests; an error's words are in its details
	renews, foot, tip           string
	scope                       string // the models both windows are for, when not all
}

func faceOf(w *client.Workspace, a client.Account) face {
	f := face{icon: a.Icon, provider: a.Provider, title: a.Label, mask: a.Mask, source: quotaview.CardSource(w, a), plan: quotaview.PlanName(a.Plan),
		renews: quotaview.RenewText(a), tip: quotaview.UsageTip(a)}
	if a.Kind == client.KindLAN { // another machine's pool, borrowed
		f.title = nui.T("From {0}", a.Label)
	}
	f.pill, f.state = cardState(a)
	rest := quotaview.Resting(a)
	ws := cardWindows(a, time.Now())
	if len(ws) == 2 && ws[0].Scope != "" && ws[0].Scope == ws[1].Scope {
		// Both are of the same models: said once, in the foot.
		f.scope = nui.T("Limits for {0} models", nui.T(ws[0].Scope))
		ws[0].Scope, ws[1].Scope = "", ""
	}
	for i, q := range ws {
		x := window{nui.QuotaWindowName(q), nui.ResetText(q.ResetAt), max(0, 100-int(q.UsedPercent+0.5))}
		if x.left == 0 && rest {
			x.reset = nui.RecoverText(a.RestUntil) // when the account serves again, not the window's reset
		}
		f.windows[i] = x
	}
	if len(ws) == 0 {
		f.none = nui.T("No quota reading")
		for _, q := range a.Windows {
			if q.Kind == "balance" {
				f.none = nui.QuotaLine(client.Account{Windows: []client.QuotaWindow{q}}) // "Balance $12.30"
			}
		}
	}
	if rest && a.RestWhy != "" {
		f.why = quotaview.RestReason(a.RestWhy)
	}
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
	f.foot = strings.Join(foot, " · ")
	if f.foot == "" {
		f.foot = nui.T("No requests today")
	}
	return f
}

// accountCard is one account of the pool (.card, SPEC §6): its logo,
// name, plan and state; its 5-hour and weekly windows side by side; what
// it served today. Clicking it opens its details over the page
// (quotaview.Detail): a popover by the card, a sheet on a phone. Nothing
// unfolds in the grid. Opened by a link (?account=), it is scrolled to and
// marked for a moment.
func (p *page) accountCard(id string) {
	k := nui.Tok()
	a := nui.PickList(p.Page, func(w *client.Workspace) client.Account {
		if i := slices.IndexFunc(w.Accounts, func(a client.Account) bool { return a.ID == id }); i >= 0 {
			return w.Accounts[i]
		}
		return client.Account{}
	})
	at := nui.Pick(p.Page, func(w *client.Workspace) face { return faceOf(w, a.Get()) })
	open := ui.NewSignal(false)
	marked := func() bool { return p.marked.Get() == id }
	card := kit.CardButton().Style(s.LineHeight(1.4), s.When(marked, s.BorderWidth(2), s.BorderColor(k.Accent), s.Hover(s.BorderColor(k.Accent))))
	card.OnClick(func() { open.Set(!open.Peek()) })
	ui.Watch(func() bool { return p.Query("account") == id }, func(on, _ bool) {
		if on {
			card.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
		}
	})
	ed, canEdit := p.App.Backend().Source().(client.QuotaRoutingAPI)
	ui.Show(func() bool { return canEdit && p.full() && (a.Get().Editable || a.Get().Removable) }, func() {
		nui.ContextMenu(card, func(m *nui.Menu) { quotaview.Menu(p.Page, a.Get(), ed)(m) }) // right-click: the detail's "⋯" menu
	})
	card.Children(func() { ui.DynamicOn(at.Get, drawFace) })
	kit.Popover(card, open, kit.PopoverOpts{Width: 380}, func(func()) { quotaview.Detail(p.Page, id) })
}

func drawFace(f face) {
	k := nui.Tok()
	small := func(text string, look ...s.Attr) ui.Element {
		return ui.Text(text).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Of(look...))
	}
	kit.Row().Style(s.Gap(10)).Children(func() {
		kit.Avatar(f.icon, f.provider, 30)
		// The plan's chip goes on the source's line: beside the name it
		// left four cards in a row "Cla…" and "O…".
		ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Shrink(1), s.Gap(2), s.LineHeight(1.25)).Children(func() {
			ui.Text(f.title).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true)).Tooltip(strings.TrimSpace(f.title + "  " + f.mask))
			kit.Row().Style(s.Gap(6)).Children(func() {
				small(f.source, s.Shrink(1), s.MinWidth(0))
				if f.plan != "" {
					kit.Chip(f.plan).Style(s.NoShrink(true))
				}
			})
		})
		kit.Pill(f.pill, f.state)
	})
	// The two windows side by side: 5 hours and the week, each its bar,
	// what is left and when it resets.
	if f.none != "" {
		small(f.none)
	} else {
		ui.Row().Style(s.Gap(14), s.Align(s.Start)).Children(func() {
			for _, x := range f.windows {
				if x.name != "" {
					// A window not begun has no reset: its line stays, so that
					// the cards of a row line up.
					kit.QuotaLine(x.name, x.left, cmp.Or(x.reset, "\u00a0")).Style(s.Grow(1), s.Basis(0))
				}
			}
		})
	}
	if f.why != "" {
		small(f.why, s.TextColor(k.OrangeFG))
	}
	// The foot (.card's last row): over a hairline, what it served, at the
	// card's bottom however much stands above it.
	ui.Spacer()
	ui.Box().Style(s.Height(0.5), s.Background(k.Hairline), s.NoShrink(true))
	kit.Row().Children(func() {
		if f.renews != "" {
			small(nui.T("Renews"), s.NoShrink(true))
			small(f.renews, s.TextColor(k.Text), s.NoShrink(true))
		}
		if f.scope != "" {
			small(f.scope, s.Shrink(1), s.MinWidth(0))
		}
		ui.Spacer()
		small(f.foot, s.NoShrink(true)).Tooltip(f.tip)
	})
}

// cardWindows are the two windows a card shows: its 5-hour and weekly
// ones; of an account whose windows are each for some models
// (Antigravity: Gemini's, and Claude's and GPT's), the pair with least
// left; else the first others. No balance, and none that ended long ago (a
// model the vendor no longer lists).
func cardWindows(a client.Account, now time.Time) []client.QuotaWindow {
	var all []client.QuotaWindow
	for _, q := range a.Windows {
		if q.Kind == "balance" || q.Scope != "" && !q.ResetAt.IsZero() && now.Sub(q.ResetAt) > 24*time.Hour {
			continue
		}
		all = append(all, q.Current(now))
	}
	find := func(kind, scope string) (client.QuotaWindow, bool) {
		i := slices.IndexFunc(all, func(q client.QuotaWindow) bool { return q.Kind == kind && q.Scope == scope })
		if i < 0 {
			return client.QuotaWindow{}, false
		}
		return all[i], true
	}
	pair := func(scope string) (out []client.QuotaWindow) {
		for _, kind := range []string{"5h", "week"} {
			if q, ok := find(kind, scope); ok {
				out = append(out, q)
			}
		}
		return out
	}
	best := pair("")
	if len(best) == 0 {
		most := -1.0
		for _, q := range all {
			if ps := pair(q.Scope); len(ps) == 2 && max(ps[0].UsedPercent, ps[1].UsedPercent) > most {
				best, most = ps, max(ps[0].UsedPercent, ps[1].UsedPercent)
			}
		}
	}
	for _, q := range all {
		if len(best) < 2 && !slices.ContainsFunc(best, func(o client.QuotaWindow) bool { return o.Kind == q.Kind && o.Scope == q.Scope }) {
			best = append(best, q)
		}
	}
	return best[:min(2, len(best))]
}

// ownOutCard is an own login kept out of the pool: the size of an
// account's card, dimmed, with who is signed in and the switch (no
// "Not in the pool" pill: 未加入 over the switch 加入额度池 said it twice).
func (p *page) ownOutCard(provider string) {
	k := nui.Tok()
	o := nui.Pick(p.Page, func(w *client.Workspace) client.OwnLogin {
		if i := slices.IndexFunc(w.OwnLogins, func(o client.OwnLogin) bool { return o.Provider == provider }); i >= 0 {
			return w.OwnLogins[i]
		}
		return client.OwnLogin{}
	})
	kind := o.Peek().Kind
	agent := quotaview.OwnAgent(kind)
	// Its own height, not its row's: beside a full card it would be half empty.
	kit.Card().Style(s.LineHeight(1.4), s.AlignSelf(s.Start)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Opacity(.55)).Children(func() {
			kit.Avatar(client.IconFor(provider, kind), provider, 30)
			ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Shrink(1), s.LineHeight(1.25)).Children(func() {
				ui.Text(func() string { return cmp.Or(o.Get().Label, nui.T("Signed out")) }).
					Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true)).Tooltip(func() string { return o.Get().Label })
				ui.Text(agent).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
			})
		})
		quotaview.OwnSwitch(p.Page, o.Get)
		// One line: the change of person is told by the switch's own line.
		nui.ShownLine(func() string {
			switch {
			case quotaview.OwnChange(p.Workspace(), o.Get()) != "":
				return ""
			case quotaview.OwnOnly(kind):
				return nui.T("Paddock cannot sign in to {0} itself: this login is the way to use it.", agent)
			}
			return nui.T("Paddock does not use it until it is in the pool.")
		}, nil, s.FontSize(nui.FSXs), s.TextColor(k.Text3))
	})
}
