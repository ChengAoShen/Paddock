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

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// SignedOn is the machine an account was signed in on: the one its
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

// Source is where an account comes from, under its name: its vendor and
// the machine it was signed in on.
func Source(w *client.Workspace, a client.Account) string {
	if a.Kind == client.KindLAN {
		return nui.T("Another machine's pool, on the local network")
	}
	from := nui.ProviderName(cmp.Or(a.Kind, a.Provider), a.Provider)
	if m := SignedOn(w, a); m != "" {
		from += " · " + nui.T("Signed in on {0}", m)
	}
	return from
}

// CardSource is Source for a card, without the machine when it is the Hub:
// the page's head names it, and on each card it cut the vendor's line short.
func CardSource(w *client.Workspace, a client.Account) string {
	if m := SignedOn(w, a); m == "" || w == nil || m != w.Hub.Name {
		return Source(w, a)
	}
	return nui.ProviderName(cmp.Or(a.Kind, a.Provider), a.Provider)
}

// PlanName is a plan as people write it, from the vendor's own word
// ("team", "sci_plus", "g1-pro-tier").
func PlanName(plan string) string {
	if plan == "" || strings.ToLower(plan) != plan {
		return plan // written for people already
	}
	p := strings.TrimSuffix(strings.TrimPrefix(plan, "g1-"), "-tier")
	words := strings.FieldsFunc(p, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// Menu is an account's menu, its details' "⋯" and its card's right click:
// change its key, remove it, sign out.
func Menu(p *nui.Page, a client.Account, ed client.QuotaRoutingAPI) func(m *nui.Menu) {
	return func(m *nui.Menu) {
		if a.Editable {
			m.Item(nui.T("Change key…")).OnClick(func() { changeKey(p, a, ed) })
			m.Item(nui.T("Remove from the pool")).OnClick(func() {
				p.App.Do(func(ctx context.Context, _ client.Source) error { return ed.RemoveProvider(ctx, a.Provider) }, nil)
			})
		}
		if a.Removable {
			m.Item(nui.T("Sign out and remove")).OnClick(func() {
				acct := strings.TrimPrefix(a.ID, a.Provider+"/")
				p.App.Do(func(ctx context.Context, _ client.Source) error { return ed.RemoveAccount(ctx, a.Provider, acct) }, nil)
			})
		}
	}
}

// account is an account's details as they show: the account itself (its
// last known, should it leave the pool while they are open), and what the
// rest of the workspace says of it.
type account struct {
	p *nui.Page
	*ui.Memo[client.Account]
	rest *ui.Memo[bool] // it rests now
	full *ui.Memo[bool] // this device may change the pool
}

func accountOf(p *nui.Page, id string) account {
	var last client.Account
	return account{
		p: p,
		Memo: nui.PickList(p, func(w *client.Workspace) client.Account {
			for _, a := range w.Accounts {
				if a.ID == id {
					last = a
				}
			}
			return last
		}),
		rest: nui.Pick(p, func(w *client.Workspace) bool {
			for _, a := range w.Accounts {
				if a.ID == id {
					return Resting(a)
				}
			}
			return false
		}),
		full: nui.Pick(p, func(w *client.Workspace) bool { return nui.Can(w, "full") }),
	}
}

// line is a small line of the details, gone while it has nothing to say.
func (a account) line(text func(client.Account) string, tip func(client.Account) string, look ...s.Attr) {
	var hover func() string
	if tip != nil {
		hover = func() string { return tip(a.Get()) }
	}
	nui.ShownLine(func() string { return text(a.Get()) }, hover, append([]s.Attr{s.FontSize(nui.FSXs)}, look...)...)
}

// Detail is what the popover of account id shows: its name and menu;
// whether it is in the pool (this machine's own login); every window with
// its bar and reset; credits, why it rests, how fresh the reading is;
// signing in again; its attributes as chips (cost tier and the rest).
func Detail(p *nui.Page, id string) {
	k := nui.Tok()
	a := accountOf(p, id)
	own := nui.Pick(p, func(w *client.Workspace) client.OwnLogin {
		for _, login := range OwnShown(w) {
			if OwnAccount(w.Accounts, login) != nil && login.Account == id {
				return login
			}
		}
		return client.OwnLogin{}
	})
	ed, canEdit := p.App.Backend().Source().(client.QuotaRoutingAPI)
	oneLine := s.SingleLine(true)
	ui.Column().Style(s.Gap(10), s.MinWidth(0), s.LineHeight(1.4)).Children(func() {
		kit.Row().Style(s.Gap(10)).Children(func() {
			ui.DynamicOn(func() [2]string { x := a.Get(); return [2]string{x.Icon, x.Provider} }, func(mark [2]string) {
				kit.Avatar(mark[0], mark[1], 30)
			})
			ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Shrink(1), s.LineHeight(1.25)).Children(func() {
				title := func() string {
					if x := a.Get(); x.Kind == client.KindLAN {
						return nui.T("From {0}", x.Label)
					}
					return a.Get().Label
				}
				ui.Text(title).Style(s.FontSize(nui.FSH2), s.FontWeight(600), s.TextColor(k.Text), oneLine).
					Tooltip(func() string { return strings.TrimSpace(title() + "  " + a.Get().Mask) })
				a.line(func(x client.Account) string { return cmp.Or(PlanName(x.Plan), Source(p.Workspace(), x)) }, nil, s.TextColor(k.Text3), oneLine)
			})
			ui.Show(func() bool { x := a.Get(); return canEdit && a.full.Get() && (x.Editable || x.Removable) }, func() {
				nui.MenuButton(nui.IconBtn("more", nui.T("More"), 14), func(m *nui.Menu) { Menu(p, a.Get(), ed)(m) }, nui.MenuEnd)
			})
		})
		ui.Show(func() bool { return own.Get().Kind != "" }, func() { OwnSwitch(p, own.Get) })
		a.line(func(x client.Account) string {
			if x.Paused {
				return PausedText(x)
			}
			return ""
		}, nil, s.TextColor(k.OrangeFG))
		a.priorityRow()
		a.line(func(x client.Account) string {
			switch n := len(x.Sessions); n {
			case 0:
				return ""
			case 1:
				return nui.T("1 conversation on it now")
			default:
				return nui.T("{0} conversations on it now", n)
			}
		}, func(x client.Account) string { return SessionsTip(p.Workspace(), x.Sessions) }, s.TextColor(k.Text2), oneLine)
		a.line(func(x client.Account) string {
			if x.Requests > 0 {
				return nui.T("{0} requests today", x.Requests)
			}
			return ""
		}, UsageTip, s.TextColor(k.Text3), oneLine)
		a.windows()
		a.renewRow()
		a.line(func(x client.Account) string { return nui.CreditsText(x.Credits) }, func(x client.Account) string {
			if x.OnCredits() {
				return nui.T("Once a window is used up, ChatGPT spends these credits and Paddock keeps using the account.")
			}
			return nui.T("With no credits left, a used-up window rests the account until it renews.")
		}, oneLine, s.TextColor(k.Text3), s.When(func() bool { x := a.Get(); return x.OnCredits() }, s.TextColor(k.Text2)))
		a.line(func(x client.Account) string {
			if a.rest.Get() && x.RestWhy != "" {
				return RestReason(x.RestWhy)
			}
			return ""
		}, nil, s.TextColor(k.OrangeFG))
		expired := func() bool { return SignInExpired(a.Get()) }
		a.line(func(x client.Account) string { line, _ := UsageNote(p.Workspace(), x); return line },
			func(x client.Account) string { _, raw := UsageNote(p.Workspace(), x); return raw },
			s.TextColor(k.Text3), s.When(func() bool { return a.Get().Error != "" && !expired() }, s.TextColor(k.RedFG)))
		ui.Show(func() bool { return a.full.Get() && expired() }, func() {
			// The Quotas page's add sheet at Claude's sign-in, as "Sign in on
			// {Hub}" opens it.
			nui.Btn(nui.T("Sign in again"), "person.crop.circle", nui.BtnDefault, nui.BtnSm).Style(s.AlignSelf(s.Start)).
				OnClick(func() { p.Go("/quotas?add=claude") })
		})
		kit.Row().Style(s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(a.chips)
			a.pauseBtn()
		})
	})
}

// windows are the account's windows, each with its bar and reset, made
// again as one of them changes.
func (a account) windows() {
	type shown struct {
		Windows []client.QuotaWindow
		Until   time.Time
		Rest    bool
	}
	key := nui.PickList(a.p, func(*client.Workspace) shown {
		x := a.Get()
		return shown{x.Windows, x.RestUntil, a.rest.Get()}
	})
	ui.DynamicOnFunc(key.Get, func(v shown) {
		nui.QuotaBarsWith(client.Account{Windows: v.Windows, RestUntil: v.Until}, v.Rest)
	}, nil)
}

// chip is one attribute of an account and what it means.
type chip struct{ text, tip string }

// chips is a card's bottom row: its category, cost tier, weekly
// protection, off-peak discount, 1M context, fast mode, this machine's
// login and the machine it was signed in on. How Paddock ran Claude Code
// last (interactive or -p) is its own business: the log has it.
func (a account) chips() {
	list := nui.PickList(a.p, func(w *client.Workspace) []chip { return chipsOf(w, a.Get()) })
	ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
		ui.For(list, func(c chip) string { return c.text }, func(c chip) {
			el := kit.Chip(c.text)
			if c.tip != "" {
				el.Tooltip(c.tip)
			}
		})
	})
}

func chipsOf(w *client.Workspace, a client.Account) []chip {
	cat := catName[a.Category]
	if cat == "" {
		cat = a.Category
	}
	l := []chip{{text: nui.T(cat)}}
	add := func(on bool, text, tip string) {
		if on {
			l = append(l, chip{text, tip})
		}
	}
	add(a.CostTier != "", nui.T("Cost tier · {0}", cmp.Or(a.TierLabel, a.CostTier)), a.TierReason)
	add(a.LongWindowProtected, nui.T("Weekly quota protected"), "")
	add(a.OffPeak, nui.T("Off-peak discount"), "")
	long := LongTip(a)
	add(long != "", nui.T("1M context"), long)
	fast := nui.T("Fast mode for {0}", strings.Join(a.Fast, ", "))
	if a.FastNote != "" {
		fast += " (" + nui.T(a.FastNote) + ")"
	}
	add(len(a.Fast) > 0, nui.T("Fast mode"), fast)
	add(len(a.Offers) > 0, nui.T("Models it can use · {0}", len(a.Offers)), strings.Join(a.Offers, "\n"))
	agent := OwnAgent(cmp.Or(a.Kind, a.Provider))
	add(a.Own, nui.T("This machine's {0} login", agent), nui.T("The sign-in {0} on this machine uses. In the pool, a /login there changes who the pool uses.", agent))
	on := SignedOn(w, a)
	add(on != "", on, nui.T("Signed in on {0}", on))
	return l
}

// UsageTip is an account's tokens and cost today, for its requests line.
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

// RestReason is why an account rests, as the pool says it (its failure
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

// SessionsTip names the sessions on an account now, by their agent and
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

// LongTip says which models' 1M context the plan has: included, or on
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

// changeKey asks for a new key of an API-key account.
func changeKey(p *nui.Page, a client.Account, ed client.QuotaRoutingAPI) {
	p.App.OpenDialog(func(open *ui.Signal[bool]) {
		key := ui.NewSignal("") // the Hub's to keep, not this app's
		typed := func() string { return strings.TrimSpace(key.Get()) }
		save := func(done func()) {
			k := typed()
			if k == "" {
				return
			}
			done()
			p.App.Do(func(ctx context.Context, _ client.Source) error { return ed.SetProviderKey(ctx, a.Provider, k) }, nil)
		}
		nui.Modal(open, nui.T("Change the key of {0}", a.Label), 440, func(done func()) {
			nui.TextBox(key, nui.T("API key")).Password(true).OnSubmit(func() { save(done) }).AutoFocus()
		}, func(done func()) {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
			nui.Btn(nui.T("Save"), "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool { return typed() == "" }).OnClick(func() { save(done) })
		}, nui.Busy(func() bool { return typed() != "" }))
	})
}

// SignInExpired: a Claude account's sign-in ran out (claudeauth.ErrExpired).
// The Hub does not start Claude Code only to renew it for a usage read:
// it renews on the account's next run, or the person signs in again.
func SignInExpired(a client.Account) bool {
	return (a.Kind == "claude" || a.Provider == "claude") && strings.Contains(a.Error, "Claude sign-in expired")
}

// SignInRefused: Claude Code cannot use the account's sign-in any more
// (providers.ClaudeSignInRefused): it must be made again.
func SignInRefused(a client.Account) bool {
	return strings.HasPrefix(a.Error, "Claude sign-in refused")
}

// UsageNote is a card's line on its usage when the windows alone do not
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
	case SignInRefused(a) && a.Own:
		// "on {0} itself": over SSH it signs in to a file, not the keychain
		// the Hub's Claude Code reads
		return nui.T("This sign-in ended. In a terminal on {0} itself (not over SSH), run: claude auth login", hub), a.Error
	case SignInRefused(a):
		return nui.T("This sign-in ended. Sign in to this account again with Add subscription."), a.Error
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
