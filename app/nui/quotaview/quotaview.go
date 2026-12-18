// Package quotaview is an account of the pool as both resource pages show
// it (docs/SPEC-界面.md §6, §7): the details that float over the Quotas
// page's card and the Routing page's account box alike, and the small
// words about an account (where it comes from, why it rests, how fresh
// its reading is). The pages do not import each other (DESIGN-代码结构.md
// §三); they meet here.
package quotaview

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// signedOn is the machine an account was signed in on: the one its
// sign-in was copied from, else the Hub; "" for what is no sign-in (an
// API key).
func SignedOn(w *client.Workspace, a client.Account) string {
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
func CanManage(w *client.Workspace) bool {
	return w.Hub.Perm == "" || w.Hub.Perm == "full"
}

// source is where an account comes from, under its name: its vendor and
// the machine it was signed in on.
func Source(w *client.Workspace, a client.Account) string {
	if a.Kind == client.KindLAN {
		return nui.T("Another machine's pool, on the local network")
	}
	s := cmp.Or(nui.VendorName(a.Kind, ""), a.Provider)
	if m := SignedOn(w, a); m != "" {
		s += " · " + nui.T("Signed in on {0}", m)
	}
	return s
}

// cardMenu is an account's "⋯" menu: change its key, remove it, sign out.
func Menu(p *nui.Page, a client.Account, ed client.QuotaRoutingAPI) func(m *ui.Menu) {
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
func Detail(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account) {
	for _, login := range OwnShown(w) {
		if OwnAccount([]client.Account{a}, login) != nil {
			detail(c, p, w, a, &login, CanManage(w))
			return
		}
	}
	detail(c, p, w, a, nil, CanManage(w))
}

// accountDetail is what an account's popover shows: its name and menu;
// whether it is in the pool (this machine's own login); every window with
// its bar and reset; credits, why it rests, how fresh the reading is;
// signing in again; its attributes as chips (cost tier and the rest).
func detail(c *ui.Context, p *nui.Page, w *client.Workspace, a client.Account, own *client.OwnLogin, full bool) {
	k := nui.Tok(c)
	ed, canEdit := p.App.Backend().Source().(client.QuotaRoutingAPI)
	canEdit = canEdit && full && (a.Editable || a.Removable)
	rest := Resting(a)
	ui.Column(c).Gap(10).MinWidth(0).LineHeight(1.4).Children(func() {
		kit.Row(c).Gap(10).Children(func() {
			kit.Avatar(c, a.Icon, a.Provider, 30)
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).LineHeight(1.25).Children(func() {
				title := a.Label
				if a.Kind == client.KindLAN {
					title = nui.T("From {0}", a.Label)
				}
				ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).SingleLine().Tooltip(strings.TrimSpace(title + "  " + a.Mask))
				if sub := cmp.Or(a.Plan, Source(w, a)); sub != "" {
					ui.Text(c, sub).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
				}
			})
			if canEdit {
				nui.IconBtn(c, "more", nui.T("More"), 14).PopoverMenuButton(Menu(p, a, ed), MenuLook(c))
			}
		})
		if own != nil {
			OwnSwitch(c, p, w, *own, full)
		}
		if a.Paused {
			ui.Text(c, PausedText(a)).FontSize(nui.FSXs).TextColor(k.OrangeFG)
		}
		priorityRow(c, p, w, a)
		if n := len(a.Sessions); n > 0 {
			on := nui.T("{0} conversations on it now", n)
			if n == 1 {
				on = nui.T("1 conversation on it now")
			}
			ui.Text(c, on).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Tooltip(SessionsTip(w, a.Sessions))
		}
		if a.Requests > 0 {
			ui.Text(c, nui.T("{0} requests today", a.Requests)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(UsageTip(a))
		}
		nui.QuotaBarsWith(c, a, nui.QuotaBarsOpts{Rest: rest, ColorOf: func(left int) ui.Color { return kit.QuotaColor(c, left) }})
		renewRow(c, p, w, a)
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
			ui.Text(c, RestReason(a.RestWhy)).FontSize(nui.FSXs).TextColor(k.OrangeFG)
		}
		if line, raw := UsageNote(w, a); line != "" {
			col := k.Text3
			if a.Error != "" && !SignInExpired(a) {
				col = k.RedFG
			}
			note := ui.Text(c, line).FontSize(nui.FSXs).TextColor(col)
			if raw != "" {
				note.Tooltip(raw)
			}
		}
		if full && SignInExpired(a) {
			if nui.Btn(c, nui.T("Sign in again"), "person.crop.circle", nui.BtnDefault, nui.BtnSm).AlignSelf(ui.Start).Clicked() {
				signInAgain(p)
			}
		}
		kit.Row(c).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { chips(c, p, a) })
			pauseBtn(c, p, w, a)
		})
	})
}

// accountChips is a card's bottom row: its category, cost tier, weekly
// protection, off-peak discount, 1M context, fast mode, this machine's
// login and the machine it was signed in on. How Paddock ran Claude Code
// last (interactive or -p) is its own business: the log has it.
func chips(c *ui.Context, p *nui.Page, a client.Account) {
	ui.Row(c).Wrap().Gap(6).Children(func() {
		cat := catName[a.Category]
		if cat == "" {
			cat = a.Category
		}
		Chip(c, nui.T(cat))
		if a.CostTier != "" {
			Chip(c, nui.T("Cost tier · {0}", cmp.Or(a.TierLabel, a.CostTier))).Tooltip(a.TierReason)
		}
		if a.LongWindowProtected {
			Chip(c, nui.T("Weekly quota protected"))
		}
		if a.OffPeak {
			Chip(c, nui.T("Off-peak discount"))
		}
		if tip := LongTip(a); tip != "" {
			Chip(c, nui.T("1M context")).Tooltip(tip)
		}
		if len(a.Fast) > 0 {
			tip := nui.T("Fast mode for {0}", strings.Join(a.Fast, ", "))
			if a.FastNote != "" {
				tip += " (" + nui.T(a.FastNote) + ")"
			}
			Chip(c, nui.T("Fast mode")).Tooltip(tip)
		}
		if a.Own {
			OwnChip(c, a)
		}
		if m := SignedOn(p.Workspace(), a); m != "" {
			Chip(c, m).Tooltip(nui.T("Signed in on {0}", m))
		}
	})
}

// usageTip is an account's tokens and cost today, for its requests line.
func UsageTip(a client.Account) string {
	var parts []string
	if t := a.TokensIn + a.TokensOut; t > 0 {
		parts = append(parts, nui.T("{0} tokens", Tokens(t)))
	}
	// the cache's part, split as the routing log and the session's
	// context card split it (client.SplitTokens)
	if sp := client.SplitTokens(a.TokensIn, a.CacheRead, a.CacheWrite, a.TokensOut); sp.Read+sp.Write > 0 {
		parts = append(parts, nui.TokensTip(sp))
	}
	if a.CostUSD > 0 || a.CostCNY > 0 {
		parts = append(parts, nui.T("{0} at API prices", Money(a.CostUSD, a.CostCNY)))
	}
	return strings.Join(parts, " · ")
}

// cardMenuLook is the card's "⋯" menu: the app's menu glass, lined up
// with the button's end so it opens over its own card.
func MenuLook(c *ui.Context) ui.PopoverMenuButtonOptions {
	return nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd})
}

// restReason is why an account rests, as the pool says it (its failure
// kinds); a reason it does not know is shown as it came.
func RestReason(why string) string {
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
func SessionsTip(w *client.Workspace, ids []string) string {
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
func LongTip(a client.Account) string {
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
func Chip(c *ui.Context, s string) ui.Element { return nui.Chip(c.Key(s), "", s) }

// ── Formatting (lib.ts) ─────────────────────────────────────

func Tokens(n int64) string {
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

func Money(usd, cny float64) string {
	if usd == 0 && cny > 0 {
		return fmt.Sprintf("¥%.2f", cny)
	}
	if usd >= 100 {
		return fmt.Sprintf("$%.0f", usd)
	}
	return fmt.Sprintf("$%.2f", usd)
}

// keyEdit is the Change key sheet, an App's own (keyEditOf).
type keyEdit struct {
	open                 bool
	provider, label, key string
}

func keyEditOf(a *nui.App) *keyEdit {
	return nui.StateOf[keyEdit](a, "quotas.keyEdit", nil)
}

func KeyEditDialog(c *ui.Context, p *nui.Page) {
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

// SignInExpired: a Claude account's sign-in ran out (claudeauth.ErrExpired).
// The Hub does not start Claude Code only to renew it for a usage read:
// it renews on the account's next run, or the person signs in again.
func SignInExpired(a client.Account) bool {
	return (a.Kind == "claude" || a.Provider == "claude") && strings.Contains(a.Error, "Claude sign-in expired")
}

// signInAgain opens the Quotas page's add sheet at Claude's sign-in
// (?add=claude), as "Sign in on {Hub}" does; the sheet is that page's.
func signInAgain(p *nui.Page) {
	p.Go("/quotas?add=claude")
}

// usageNote is a card's line on its usage when the windows alone do not
// say it: why the Hub could not read it (in plain words; raw, the vendor's
// own, for the tooltip), that it is being read (none yet), or how old the
// windows shown are (kept from before the Hub started, or long unread).
// "" when the windows are fresh or the account has none (an API key).
func UsageNote(w *client.Workspace, a client.Account) (line, raw string) {
	hub := nui.T("The Hub")
	if w != nil && w.Hub.Name != "" {
		hub = w.Hub.Name
	}
	switch {
	case SignInExpired(a):
		// the account still serves: its sign-in renews on its next run
		return nui.T("Usage can't be read for now · it picks up again the next time the account is used"), a.Error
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

// Resting: the account rests now (a cooldown not yet over).
func Resting(a client.Account) bool { return !a.RestUntil.IsZero() && a.RestUntil.After(time.Now()) }

// catName are the account categories' names, English.
var catName = map[string]string{"subscription": "Subscription", "coding-plan": "Coding plan", "payg": "Pay-as-you-go", "local": "Local"}
