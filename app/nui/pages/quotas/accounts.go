package quotas

import (
	"cmp"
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

// The Quotas page's ① and ② (0.0.22, docs/DESIGN-权限通讯额度-0.0.22.md
// §一.3): one list of accounts, by vendor, each a row with its 5-hour and
// weekly windows and its priority, and under each vendor who the next
// conversation uses; then how an account is chosen, for direct
// conversations and the gateway alike.

// directKinds are the vendors whose programs run direct, in the order the
// page lists them, with the program that runs on them.
var directKinds = []struct{ kind, program string }{{"claude", "Claude Code"}, {"codex", "Codex"}, {"antigravity", "Antigravity"}}

// switchable: kind's direct conversations move between its accounts
// (Antigravity keeps one sign-in per machine).
func switchable(kind string) bool { return kind == "claude" || kind == "codex" }

// vendorBlock is one vendor's accounts.
type vendorBlock struct {
	kind, name string
	accounts   []client.Account
	owns       []client.OwnLogin // own logins kept out of the pool
}

// vendorBlocks are w's subscription accounts by vendor: the direct ones
// first, the other subscriptions after; rest are the accounts of no
// subscription (keys, coding plans, local models, borrowed pools).
func vendorBlocks(w *client.Workspace) (blocks []*vendorBlock, rest []client.Account) {
	byKind := map[string]*vendorBlock{}
	get := func(kind string) *vendorBlock {
		if b := byKind[kind]; b != nil {
			return b
		}
		name, _ := vendorOf(kind)
		for _, d := range directKinds {
			if d.kind == kind {
				name = d.program
			}
		}
		b := &vendorBlock{kind: kind, name: cmp.Or(name, kind)}
		byKind[kind] = b
		return b
	}
	for _, d := range directKinds {
		if _, ok := client.DirectFor(w, d.kind); ok {
			blocks = append(blocks, get(d.kind))
		}
	}
	for _, a := range w.Accounts {
		kind := cmp.Or(a.Kind, a.Provider)
		if a.Category != "subscription" || a.Kind == client.KindLAN || kind == "" {
			rest = append(rest, a)
			continue
		}
		b := byKind[kind]
		if b == nil {
			b = get(kind)
			blocks = append(blocks, b)
		}
		b.accounts = append(b.accounts, a)
	}
	for _, o := range quotaview.OwnShown(w) {
		if quotaview.OwnAccount(w.Accounts, o) != nil {
			continue
		}
		b := byKind[o.Kind]
		if b == nil {
			b = get(o.Kind)
			blocks = append(blocks, b)
		}
		b.owns = append(b.owns, o)
	}
	// Directly used vendors first, in their order; the rest as found.
	rank := func(kind string) int {
		for i, d := range directKinds {
			if d.kind == kind {
				return i
			}
		}
		return len(directKinds)
	}
	slices.SortStableFunc(blocks, func(a, b *vendorBlock) int { return rank(a.kind) - rank(b.kind) })
	blocks = slices.DeleteFunc(blocks, func(b *vendorBlock) bool { return len(b.accounts) == 0 && len(b.owns) == 0 })
	return blocks, rest
}

// ordered is b's accounts in the order a new conversation takes them
// (the gateway's direct pick) where it says, else by priority.
func (b *vendorBlock) ordered(p *nui.Page, w *client.Workspace) []client.Account {
	out := slices.Clone(b.accounts)
	pos := map[string]int{}
	if d, ok := client.DirectFor(w, b.kind); ok {
		for i, a := range d.Accounts {
			pos[a.Key()] = i + 1
		}
	}
	slices.SortStableFunc(out, func(x, y client.Account) int {
		if px, py := pos[x.ID], pos[y.ID]; px != py && px > 0 && py > 0 {
			return px - py
		}
		return quotaview.PriorityRank(quotaview.Priority(p.App, x)) - quotaview.PriorityRank(quotaview.Priority(p.App, y))
	})
	return out
}

// accountsSection is ①: every vendor's accounts, then the keys, coding
// plans and local models.
func accountsSection(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, full bool) {
	blocks, rest := vendorBlocks(w)
	if len(blocks) == 0 && len(rest) == 0 {
		nui.Empty(c, nui.T("No accounts"), func() {
			ui.Text(c, nui.T("Signed-in subscriptions show up here on their own")).TextAlign(ui.Center)
		})
		return
	}
	ui.Column(c).Gap(12).Shrink(0).Children(func() {
		for _, b := range blocks {
			vendorCard(c.Key("v:"+b.kind), p, w, st, b, full)
		}
		if len(rest) > 0 {
			kit.Row(c).Children(func() {
				groupLabel(c, nui.T("API keys, coding plans and local models"))
				ui.Spacer(c)
			})
			g := nui.CardGrid(c, 264, 5, 12)
			if p.Phone {
				g.Columns(1)
			}
			g.Children(func() {
				for _, a := range rest {
					hl := st.focus == a.ID
					scroll := st.focused == a.ID && st.scrolled != a.ID
					if scroll {
						st.scrolled = a.ID
					}
					accountCard(c.Key(a.ID), p, a, nil, full, hl, scroll)
				}
			})
		}
	})
}

// vendorCard is one vendor: its name and 用完自动换下一个, its accounts as
// rows, and who the next conversation uses.
func vendorCard(c *ui.Context, p *nui.Page, w *client.Workspace, st *state, b *vendorBlock, full bool) {
	k := nui.Tok(c)
	pick, direct := client.DirectFor(w, b.kind)
	kit.Card(c).Gap(6).Children(func() {
		kit.Row(c).Gap(8).Children(func() {
			_, logo := vendorOf(b.kind)
			kit.Avatar(c, cmp.Or(logo, client.IconFor(b.kind)), b.name, 22)
			ui.Text(c, b.name).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Spacer(c)
			if direct && switchable(b.kind) {
				autoSwitch(c, p, w, b.kind, pick.AutoSwitch, full)
			} else if b.kind == "antigravity" {
				nui.Faint(c, nui.T("One sign-in per machine")).SingleLine().
					Tooltip(nui.T("Antigravity keeps one sign-in on a machine: its direct conversations use this machine's own login"))
			} else if _, ok := client.ProgramSignInOf(b.kind); ok && direct {
				nui.Faint(c, nui.T("New conversations take turns")).SingleLine().
					Tooltip(nui.T("Each new conversation starts on the next account; one that runs out waits for its own account, as this program cannot move a conversation"))
			}
		})
		for _, a := range b.ordered(p, w) {
			hl := st.focus == a.ID
			scroll := st.focused == a.ID && st.scrolled != a.ID
			if scroll {
				st.scrolled = a.ID
			}
			accountRow(c.Key(a.ID), p, w, a, full, hl, scroll)
		}
		for _, o := range b.owns {
			ownOutRow(c.Key("own-"+o.Provider), p, w, o, full)
		}
		if direct {
			nextLine(c, w, b, pick)
		}
	})
}

// autoSwitch is 用完自动换下一个: a direct conversation that runs out moves
// to the next account of the vendor.
func autoSwitch(c *ui.Context, p *nui.Page, w *client.Workspace, kind string, on, full bool) {
	k := nui.Tok(c)
	set, ok := p.App.Backend().Source().(client.DirectSwitcher)
	v := nui.Chosen(p.App, "quota:switch:"+kind, fmt.Sprint(on)) == "true"
	ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Tooltip(nui.T("When an account runs out, its conversations move to the next one at the end of the turn and go on")).Children(func() {
		ui.Text(c, nui.T("Move to the next when one runs out")).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
		t := nui.Toggle(c, &v)
		if !ok || !full || !quotaview.CanManage(w) {
			t.Disabled(true)
			return
		}
		if t.Changed() {
			want := v
			done := nui.Choose(p.App, "quota:switch:"+kind, fmt.Sprint(on), fmt.Sprint(want))
			p.App.DoErr(func(ctx context.Context, s client.Source) error {
				return set.SetDirectSwitch(ctx, kind, want)
			}, done)
		}
	})
}

// accountRow is one account of a vendor: who it is (本机登录 for the
// program's own login), its 5-hour and weekly windows, its priority and
// its state. Clicking it opens its details over the page.
func accountRow(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account, full, mark, scroll bool) {
	k := nui.Tok(c)
	st := accountsState(p)
	ed, canEdit := p.App.Backend().Source().(client.QuotaRoutingAPI)
	canEdit = canEdit && full && (a.Editable || a.Removable)
	row := ui.ButtonBase(c).Padding(8, 10).Radius(nui.RBtn).Gap(12).AlignItems(ui.Center).MinWidth(0)
	if p.Phone {
		row = ui.ButtonBase(c).Padding(8, 8).Radius(nui.RBtn).Gap(6).Column().AlignItems(ui.Stretch).MinWidth(0)
	}
	if row.Hovered() || st.detail == a.ID {
		row.Background(k.Hover)
	}
	if mark {
		row.Border(2, k.Accent)
	}
	if scroll {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollCenter})
	}
	if canEdit {
		row.PopoverMenu(quotaview.Menu(p, a, ed), nui.ContextLook(c))
	}
	if row.Clicked() {
		if st.detail == a.ID {
			st.detail = ""
		} else {
			st.detail = a.ID
		}
	}
	who := func() {
		who := kit.Row(c).Gap(8).MinWidth(0)
		if p.Phone {
			who.Grow(1)
		} else {
			who.Width(240).Shrink(0) // the bars line up from row to row
		}
		who.Children(func() {
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).Gap(1).LineHeight(1.25).Children(func() {
				name := a.Label
				if a.Own {
					name = nui.T("Own login")
				}
				ui.Text(c, name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Tooltip(a.Label)
				sub := quotaview.Source(w, a)
				if a.Own {
					sub = a.Label
				}
				kit.Row(c).Gap(6).Children(func() {
					ui.Text(c, sub).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1).MinWidth(0)
					if a.Plan != "" {
						kit.Chip(c, a.Plan).Shrink(0)
					}
				})
			})
		})
	}
	bars := func() {
		ws := cardWindows(a, time.Now())
		br := ui.Row(c).Gap(14).AlignItems(ui.Start).MinWidth(0)
		if !p.Phone {
			br.Grow(2).Basis(260) // in a phone's column a basis is a height
		}
		br.Children(func() {
			if len(ws) == 0 {
				ui.Text(c, nui.T("No quota reading")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
				return
			}
			for i, q := range ws {
				left := max(0, 100-int(q.UsedPercent+0.5))
				reset := nui.ResetText(q.ResetAt)
				if left == 0 && quotaview.Resting(a) {
					reset = nui.RecoverText(a.RestUntil)
				}
				kit.QuotaLine(c.Key(i), cardWindowName(q), left, reset).Grow(1).Basis(0)
			}
		})
	}
	tail := func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			switch n := len(a.Sessions); {
			case n == 1:
				ui.Text(c, nui.T("1 conversation on it now")).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Tooltip(quotaview.SessionsTip(w, a.Sessions))
			case n > 1:
				ui.Text(c, nui.T("{0} conversations on it now", n)).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Tooltip(quotaview.SessionsTip(w, a.Sessions))
			}
			quotaview.PriorityMenu(c, p, w, a)
			pill, ps := cardState(a)
			kit.Pill(c, pill, ps)
		})
	}
	row.Children(func() {
		if p.Phone {
			kit.Row(c).Gap(8).Children(func() {
				who()
				tail()
			})
			bars()
			return
		}
		who()
		bars()
		tail()
	})
	open := st.detail == a.ID
	if !open {
		return
	}
	body := func() { quotaview.Detail(c, p, w, a) }
	if p.Phone {
		kit.Sheet(c, &open, a.Label, body, nil)
	} else {
		kit.Popover(c, row, &open, kit.PopoverOpts{Width: 380}, body)
	}
	if !open && st.detail == a.ID {
		st.detail = ""
	}
}

// ownOutRow is an own login kept out of the one list: dimmed, who is
// signed in there, and the switch that puts it back.
func ownOutRow(c *ui.Context, p *nui.Page, w *client.Workspace, o client.OwnLogin, full bool) {
	k := nui.Tok(c)
	agent := quotaview.OwnAgent(o.Kind)
	ui.Column(c).Padding(8, 10).Gap(4).Children(func() {
		kit.Row(c).Gap(8).Opacity(.6).Children(func() {
			ui.Text(c, nui.T("Own login")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Text(c, cmp.Or(o.Label, nui.T("Signed out"))).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Grow(1).MinWidth(0)
			kit.Pill(c, nui.T("Not in the pool"), kit.Idle)
		})
		quotaview.OwnSwitch(c, p, w, o, full)
		if quotaview.OwnChange(w, o) == "" {
			note := nui.T("Paddock does not use it until it is in the pool.")
			if quotaview.OwnOnly(o.Kind) {
				note = nui.T("Paddock cannot sign in to {0} itself: this login is the way to use it.", agent)
			}
			ui.Text(c, note).FontSize(nui.FSXs).TextColor(k.Text3)
		}
	})
}

// nextLine says who the vendor's next conversation uses and why, or, all
// out, when the first is back.
func nextLine(c *ui.Context, w *client.Workspace, b *vendorBlock, pick client.DirectPick) {
	k := nui.Tok(c)
	text, col := "", k.Text3
	if a, ok := pick.NextAccount(); ok {
		name := a.Label
		if a.Own {
			name = nui.T("Own login")
		}
		text = nui.T("Next conversation uses: {0}", name)
		if why := nextWhy(a); why != "" {
			text = nui.T("Next conversation uses: {0} ({1})", name, why)
		}
	} else if len(pick.Accounts) > 0 {
		col = k.OrangeFG
		if pick.Until.IsZero() {
			text = nui.T("All {0} accounts are used up", b.name)
		} else {
			text = nui.T("All {0} accounts are used up; back at {1}, then conversations go on by themselves", b.name, clock(pick.Until))
		}
	}
	if text == "" {
		return
	}
	ui.Row(c).Padding(4, 10, 0, 10).Children(func() {
		ui.Text(c, text).FontSize(nui.FSXs).TextColor(col).Shrink(1)
	})
}

// nextWhy is why a account is next, in a few words: how much is left and
// when it resets.
func nextWhy(a client.DirectAccount) string {
	var parts []string
	if a.Used >= 0 {
		parts = append(parts, nui.T("{0}% left", max(0, 100-int(a.Used+0.5))))
	}
	if !a.Reset.IsZero() && a.Reset.After(time.Now()) {
		parts = append(parts, nui.T("resets {0}", clock(a.Reset)))
	}
	return strings.Join(parts, ", ")
}

// clock is a time of today as 16:00, another day's with its date.
func clock(t time.Time) string {
	t = t.Local()
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return t.Format("01-02 15:04")
}

// pickStrategies are ②'s choices: how an account is chosen, for direct
// conversations and the gateway alike.
var pickStrategies = [][3]string{
	{"", "Smart quota savings", "Accounts close to their reset and with much left go first; a week over 85% is kept for heavy work"},
	{"pace", "Even pace", "Each account lasts until it renews"},
	{"order", "In my order", "Use first, then normal, then use last; the next only when one runs out"},
	{"rotate", "Take turns", "Each new conversation starts on the next account"},
}

// strategySection is ②: one choice for every subscription's accounts.
func strategySection(c *ui.Context, p *nui.Page, w *client.Workspace, full bool) {
	k := nui.Tok(c)
	set, ok := p.App.Backend().Source().(client.StrategySetter)
	var provs []string
	count := map[string]int{}
	for _, a := range w.Accounts {
		if a.Category != "subscription" || a.Kind == client.KindLAN || slices.Contains(provs, a.Provider) {
			continue
		}
		provs = append(provs, a.Provider)
		s := a.Strategy
		if s == "smart" || s == "usage" {
			s = ""
		}
		count[s]++
	}
	cur := ""
	for _, s := range pickStrategies {
		if count[s[0]] > count[cur] {
			cur = s[0]
		}
	}
	v := nui.Chosen(p.App, "quota:strategy", cur)
	editable := ok && full && quotaview.CanManage(w) && len(provs) > 0
	kit.Card(c).Gap(2).Children(func() {
		for _, s := range pickStrategies {
			on := v == s[0]
			b := ui.ButtonBase(c.Key("st:"+s[0])).Padding(8, 10).Radius(nui.RBtn).Gap(10).AlignItems(ui.Start).Justify(ui.Start).Label(nui.T(s[1])).Disabled(!editable)
			if b.Hovered() && editable {
				b.Background(k.Hover)
			}
			if b.Clicked() && editable && !on {
				want := s[0]
				done := nui.Choose(p.App, "quota:strategy", cur, want)
				p.App.DoErr(func(ctx context.Context, src client.Source) error {
					for _, id := range provs {
						if err := set.SetStrategy(ctx, id, want); err != nil {
							return err
						}
					}
					return nil
				}, done)
			}
			b.Children(func() {
				radio(c, on)
				ui.Column(c).Gap(1).MinWidth(0).Shrink(1).Children(func() {
					t := ui.Text(c, nui.T(s[1])).FontSize(nui.FSSm).TextColor(k.Text)
					if on {
						t.FontWeight(600)
					}
					ui.Text(c, nui.T(s[2])).FontSize(nui.FSXs).TextColor(k.Text3)
				})
			})
		}
	})
	failoverNote(c, p, w)
}

// radio is a radio button's dot.
func radio(c *ui.Context, on bool) {
	k := nui.Tok(c)
	ring := ui.Box(c).Size(16, 16).Radius(8).Border(1.5, k.BtnBorder).Shrink(0).MarginTop(1).Justify(ui.Center).AlignItems(ui.Center)
	if on {
		ring.Border(1.5, k.Accent)
	}
	ring.Children(func() {
		if on {
			ui.Box(c).Size(8, 8).Radius(4).Border(4, k.Accent)
		}
	})
}
