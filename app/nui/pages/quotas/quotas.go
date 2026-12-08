// Package quotas is the native Subscriptions & quotas page (frontend/src/
// pages/quotas.tsx): one pool of subscriptions, coding plans and API keys;
// each card shows its windows, how much is used and when it resets, and
// whether it is resting.
package quotas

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
	nui.Register(nui.PageDef{Head: "quotas", Title: "Subscriptions", MaxWidth: wide, View: view})
}

// wide is .page.wide: no bound but the panel's.
const wide = 100000

// filters are the Type dropdown's choices, English.
var filters = [][2]string{
	{"all", "All"}, {"subscription", "Subscriptions"}, {"coding-plan", "Coding plans"}, {"payg", "Pay-as-you-go API"}, {"local", "Local models"},
}

var catName = map[string]string{"subscription": "Subscription", "coding-plan": "Coding plan", "payg": "Pay-as-you-go", "local": "Local"}

var windowName = map[string]string{
	"5h": "5h", "weekly": "Week", "week": "Week", "daily": "Day", "day": "Day", "monthly": "Month", "month": "Month",
	"balance": "Balance", "requests": "Requests", "": "Usage",
}

type state struct {
	filter string
}

func resting(a client.Account) bool { return !a.RestUntil.IsZero() && a.RestUntil.After(time.Now()) }

func view(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	root := ui.Column(c).Gap(16)
	if p.Phone {
		root.Gap(12)
	}
	st := ui.Local(root, "quotas", func() state { return state{filter: "all"} })
	w := p.Workspace()
	root.Children(func() {
		if w == nil {
			nui.Loading(c)
			return
		}
		rest, toks := 0, int64(0)
		for _, a := range w.Accounts {
			if resting(a) {
				rest++
			}
			toks += a.TokensIn + a.TokensOut
		}
		stats := func(pay bool) {
			nui.Glass(c, ui.Row(c).Radius(nui.RCard).Padding(10, 16).Gap(24).Shrink(0)).Children(func() {
				stat(c, fmt.Sprint(len(w.Accounts)), nui.T("Accounts"), ui.Color{})
				stat(c, fmt.Sprint(len(w.Accounts)-rest), nui.T("Available"), ui.Color{})
				var col ui.Color
				if rest > 0 {
					col = k.OrangeFG
				}
				stat(c, fmt.Sprint(rest), nui.T("Resting"), col)
				stat(c, tokens(toks), nui.T("Tokens today"), ui.Color{})
				if pay && (w.CostUSD > 0 || w.CostCNY > 0) {
					stat(c, money(w.CostUSD, w.CostCNY), nui.T("Pay-as-you-go"), ui.Color{})
				}
			})
		}
		var list []client.Account
		for _, a := range w.Accounts {
			if st.filter == "all" || a.Category == st.filter {
				list = append(list, a)
			}
		}
		cards := func() {
			g := nui.CardGrid(c, 260, 4, 14)
			if p.Phone {
				g.Columns(1)
			}
			g.Children(func() {
				for _, a := range list {
					accountCard(c.Key(a.ID), p, a)
				}
			})
		}
		if p.Phone {
			ui.Text(c, nui.T("Quotas")).FontSize(30).Bold().LetterSpacing(-0.6).TextColor(k.Text).Padding(10, 0, 8, 0)
			ui.Row(c).Justify(ui.Center).Children(func() {
				if nui.Btn(c, nui.T("Add subscription"), "plus", nui.BtnPrimary, nui.BtnMd).Clicked() {
					p.Go("/quotas?add=1")
				}
			})
			stats(false)
			cards()
			addDialog(c, p, w.Source == "live")
			keyEditDialog(c, p)
			return
		}
		ui.Row(c).AlignItems(ui.End).Gap(24).Shrink(0).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, nui.T("Subscriptions")).FontSize(nui.FSH1Lg).Bold().LetterSpacing(-0.26).TextColor(k.Text).
					Tooltip(nui.T("Every subscription, coding plan and API key goes into one pool any agent can use; when one runs out, the next takes over."))
			})
			if nui.Btn(c, nui.T("Add subscription"), "plus", nui.BtnPrimary, nui.BtnMd).Shrink(0).Clicked() {
				p.Go("/quotas?add=1")
			}
			stats(true)
		})
		ui.Row(c).Shrink(0).Children(func() {
			var opts []nui.Option
			for _, f := range filters {
				if f[0] == "all" || hasCategory(w, f[0]) {
					opts = append(opts, nui.Option{Value: f[0], Label: nui.T(f[1])})
				}
			}
			nui.Dropdown(c, &st.filter, opts, nui.DropdownOpts{Label: nui.T("Type")})
		})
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
		if len(w.Accounts) == 0 {
			nui.Empty(c, nui.T("No accounts"), func() {
				ui.Text(c, nui.T("Subscriptions you are signed in to are found on their own; add API keys to the gateway's config.")).TextAlign(ui.Center)
			})
		} else {
			orderRow(c, p, w)
			cards()
		}
		addDialog(c, p, w.Source == "live")
		keyEditDialog(c, p)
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

// stat is a figure of the stats box (.qstats): the value over its label.
func stat(c *ui.Context, v, label string, color ui.Color) {
	k := nui.Tok(c)
	if color.A == 0 {
		color = k.Text
	}
	ui.Column(c.Key(label)).Shrink(0).Children(func() {
		ui.Text(c, v).FontSize(nui.FSStat).Bold().TextColor(color).SingleLine()
		ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
	})
}

// accountCard is one account of the pool (.qcard).
func accountCard(c *ui.Context, p *nui.Page, a client.Account) {
	k := nui.Tok(c)
	ed, canEdit := p.App.Backend().Source().(client.AccountEditor)
	canEdit = canEdit && (a.Editable || a.Removable)
	rest := resting(a)
	color := vendorColor(a.Icon, k.Accent)
	// The web's line heights: 1.45 (the body's), 1.25 in the head.
	card := nui.Glass(c, ui.Column(c).Radius(nui.RPanel).Padding(16).Gap(12).MinWidth(0).LineHeight(1.45))
	if !p.Phone {
		card.MinHeight(286)
	}
	card.Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			nui.Mark(c, a.Icon, a.Provider, 34)
			ui.Column(c).MinWidth(0).Grow(1).Shrink(1).LineHeight(1.25).Children(func() {
				ui.Text(c, a.Label).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).SingleLine()
				sub := a.Plan
				if sub == "" {
					sub = a.Provider
				}
				ui.Text(c, sub).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
			})
			switch {
			case rest:
				nui.Pill(c, nui.T("Resting"), nui.ToneWarn)
			case a.Error != "":
				nui.Pill(c, nui.T("Error"), nui.ToneError)
			default:
				nui.Pill(c, nui.T("Available"), nui.ToneOK)
			}
			if canEdit {
				nui.IconBtn(c, "more", nui.T("More"), 14).PopoverMenuButton(func(m *ui.Menu) {
					if a.Editable {
						if m.Item(nui.T("Change key…")).Chosen() {
							keyEdit.provider, keyEdit.label, keyEdit.key, keyEdit.open = a.Provider, a.Label, "", true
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
				})
			}
		})
		line := a.Provider
		if a.Requests > 0 {
			line += " · " + nui.T("{0} requests today", a.Requests)
		}
		ui.Text(c, line).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		ui.Column(c).Gap(10).Children(func() {
			for i, q := range a.Windows {
				ui.Column(c.Key(i)).Gap(5).Children(func() {
					if q.Kind == "balance" {
						cur := "$"
						if q.Currency == "CNY" {
							cur = "¥"
						}
						ui.Row(c).Children(func() {
							ui.Text(c, nui.T("Balance")).FontSize(nui.FSSm).TextColor(k.Text).Grow(1)
							ui.Text(c, fmt.Sprintf("%s%.2f", cur, q.Balance)).FontSize(nui.FSSm).Bold().TextColor(k.Text)
						})
						return
					}
					pct := int(q.UsedPercent + 0.5)
					full := pct >= 100
					ui.Row(c).Children(func() {
						name := windowName[q.Kind]
						if name == "" {
							name = q.Kind
						}
						name = nui.T(name)
						if q.Scope != "" {
							name += " · " + nui.T(q.Scope)
						}
						ui.Text(c, name).FontSize(nui.FSSm).TextColor(k.Text).Grow(1)
						ui.Text(c, fmt.Sprintf("%d%%", pct)).FontSize(nui.FSSm).Bold().TextColor(k.Text)
					})
					bar := color.Mix(k.Text, .28)
					if full {
						bar = k.Orange
					}
					nui.FillBar(c, float32(pct)/100, bar, 6)
					reset := resetText(q.ResetAt, false)
					if full && rest {
						reset = resetText(a.RestUntil, true) + nui.T(", switched to the next")
					}
					ui.Text(c, reset).FontSize(nui.FSXs).TextColor(k.Text3)
				})
			}
		})
		if rest && a.RestWhy != "" {
			ui.Text(c, a.RestWhy).FontSize(nui.FSXs).TextColor(k.OrangeFG)
		}
		if a.Error != "" {
			ui.Text(c, a.Error).FontSize(nui.FSXs).TextColor(k.RedFG)
		}
		ui.Box(c).Grow(1)
		ui.Row(c).Wrap().Gap(6).Children(func() {
			cat := catName[a.Category]
			if cat == "" {
				cat = a.Category
			}
			chip(c, nui.T(cat))
			if t := a.TokensIn + a.TokensOut; t > 0 {
				chip(c, tokens(t)+" tokens")
			}
			if a.CostUSD > 0 || a.CostCNY > 0 {
				chip(c, money(a.CostUSD, a.CostCNY))
			}
		})
	})
}

// chip is a .chip with one text, as the cards' foot shows.
func chip(c *ui.Context, s string) {
	k := nui.Tok(c)
	ui.Row(c.Key(s)).Height(22).Padding(0, 7).Radius(nui.RTag).Background(k.Well).Shrink(0).Children(func() {
		ui.Text(c, s).FontSize(nui.FS2xs).FontWeight(500).TextColor(k.Text2).SingleLine()
	})
}

// addDialog is "Add a subscription or API key" (AddAccount), open while
// the query says add.
func addDialog(c *ui.Context, p *nui.Page, live bool) {
	k := nui.Tok(c)
	open := p.Query("add") != ""
	was := open
	width := float32(520)
	if login != "" {
		width = 720
	}
	nui.SheetDialog(c, &open, nui.T("Add a subscription or API key"), width, func() {
		ui.Column(c).Gap(12).Children(func() {
			if adder, ok := p.App.Backend().(nui.AccountAdder); ok && live {
				nui.SectLabel(c, nui.T("Another account of a subscription"))
				ui.Text(c, nui.T("A terminal opens: sign in there, then close it. The account joins the pool, and agents switch to it when another runs out.")).
					FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.5)
				ui.Row(c).Gap(8).Children(func() {
					for _, o := range [][2]string{{"claude", "Claude account"}, {"codex", "ChatGPT account (Codex)"}} {
						kind := o[0]
						if nui.Btn(c.Key(kind), nui.T(o[1]), "plus", nui.BtnDefault, nui.BtnMd).Disabled(login != "").Clicked() && login == "" {
							id, err := adder.AddAccount(kind, func(msg string) {
								p.App.Update(func() {
									login = ""
									p.App.Toast(msg)
								})
							})
							if err != nil {
								p.App.Toast(nui.ErrText(err))
							} else {
								login = id
							}
						}
					}
				})
				if login != "" {
					// The agent's own sign-in, right here.
					id := login
					ui.Text(c, nui.T("Sign in below. When it says you are signed in, click Done.")).FontSize(nui.FSSm).TextColor(k.Text)
					ui.Column(c.Key("login:" + id)).Height(300).Radius(8).Clip().Background(ui.Hex("#18181b")).Children(func() {
						adder.AccountTerm(c, id)
					})
					ui.Row(c).Gap(8).Children(func() {
						if nui.Btn(c, nui.T("Done"), "checkmark", nui.BtnPrimary, nui.BtnMd).Clicked() {
							adder.EndAccount(id)
						}
					})
				}
				nui.SectLabel(c, nui.T("Coding plans and API keys")).Margin(6, 0, 0, 0)
			}
			if pa, ok := p.App.Backend().Source().(client.ProviderAdder); ok && live {
				keyForm(c, p, pa)
				return
			}
			ui.Text(c, nui.T("Subscriptions you are signed in to on this machine (Claude Code, Codex, GitHub Copilot, Gemini) join the pool on their own. Coding plans and API keys go in the gateway's config:")).
				FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.5)
			nui.CodeBox(c, "paddock presets          # "+nui.T("list the providers Paddock knows")+"\npaddock accounts         # "+nui.T("show the pool and its windows"))
		})
	}, func() {
		if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
			open = false
		}
	})
	if was && !open {
		if adder, ok := p.App.Backend().(nui.AccountAdder); ok && login != "" {
			adder.EndAccount(login)
		}
		p.Replace("/quotas")
	}
}

// login is the sign-in running in the add sheet (its terminal's id).
var login string

// ── Formatting (lib.ts) ─────────────────────────────────────

// resetText says when a window resets, or the account is back (recover):
// the time of day within a day, else the date.
func resetText(at time.Time, recover bool) string {
	if at.IsZero() {
		return ""
	}
	l := at.Local()
	soon := time.Until(at) < 24*time.Hour
	if nui.Lang() == "zh" {
		verb := "重置"
		if recover {
			verb = "恢复"
		}
		if soon {
			return l.Format("15:04") + " " + verb
		}
		return fmt.Sprintf("%d 月 %d 日%s", int(l.Month()), l.Day(), verb)
	}
	verb := "resets"
	if recover {
		verb = "back"
	}
	if soon {
		return verb + " " + l.Format("15:04")
	}
	return verb + " " + l.Format("Jan 2")
}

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
	{"usage", "Least used first"},
	{"pace", "Even pace: each lasts until it renews"},
}

// orderRow picks, for each subscription with several accounts, how they
// take turns.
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
			if a.Kind == "claude" {
				pr.label = "Claude"
			} else if a.Kind == "codex" {
				pr.label = "ChatGPT"
			}
			byID[a.Provider] = pr
			list = append(list, pr)
		}
		pr.n++
	}
	set, ok := p.App.Backend().Source().(client.StrategySetter)
	if !ok {
		return
	}
	k := nui.Tok(c)
	for _, pr := range list {
		if pr.n < 2 {
			continue
		}
		ui.Row(c.Key("order:" + pr.id)).Gap(10).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, nui.T("{0}: {1} accounts take turns", pr.label, pr.n)).FontSize(nui.FSSm).TextColor(k.Text2)
			var opts []nui.Option
			for _, s := range strategies {
				opts = append(opts, nui.Option{Value: s[0], Label: nui.T(s[1])})
			}
			v := pr.strategy
			if v == "smart" {
				v = ""
			}
			if nui.Dropdown(c, &v, opts, nui.DropdownOpts{Label: nui.T("Account order")}).Changed() {
				id := pr.id
				p.App.Do(func(ctx context.Context, s client.Source) error {
					return set.SetStrategy(ctx, id, v)
				}, nil)
			}
		})
	}
}

// addForm is the add dialog's coding plan / API key form.
var addForm struct {
	presets           []client.Preset
	loaded, busy      bool
	preset, plan, key string
	err               string
}

// keyForm adds a coding plan or an API key: a vendor Paddock knows, its
// plan or region, the key.
func keyForm(c *ui.Context, p *nui.Page, pa client.ProviderAdder) {
	k := nui.Tok(c)
	f := &addForm
	if !f.loaded {
		f.loaded = true
		go func() {
			ps, err := pa.Presets(context.Background())
			p.App.Update(func() {
				f.presets = ps
				if err != nil {
					f.err = nui.ErrText(err)
				}
			})
		}()
	}
	var cur *client.Preset
	var opts []nui.Option
	for i, pr := range f.presets {
		name := pr.Name
		if nui.Lang() == "zh" && pr.NameZH != "" {
			name = pr.NameZH
		}
		opts = append(opts, nui.Option{Value: pr.ID, Label: name})
		if pr.ID == f.preset {
			cur = &f.presets[i]
		}
	}
	ui.Column(c.Key("keyform")).Gap(8).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			if nui.Dropdown(c, &f.preset, opts, nui.DropdownOpts{Placeholder: nui.T("Choose a vendor"), Field: true}).Grow(1).Changed() {
				f.plan, f.err = "", ""
			}
			if cur != nil && len(cur.Plans) > 1 {
				if f.plan == "" {
					f.plan = cur.Plans[0].ID
				}
				var po []nui.Option
				for _, pl := range cur.Plans {
					po = append(po, nui.Option{Value: pl.ID, Label: pl.Name})
				}
				nui.Dropdown(c, &f.plan, po, nui.DropdownOpts{Field: true})
			}
		})
		if cur != nil && !cur.NoKey {
			nui.TextBox(c, &f.key, nui.T("API key")).Password()
			if cur.KeysURL != "" {
				nui.Faint(c, nui.T("Get a key: {0}", cur.KeysURL)).Selectable()
			}
		}
		if f.err != "" {
			nui.ErrorText(c, f.err)
		}
		ok := cur != nil && !f.busy && (cur.NoKey || strings.TrimSpace(f.key) != "")
		ui.Row(c).Children(func() {
			if nui.Btn(c, nui.T("Add to the pool"), "plus", nui.BtnDefault, nui.BtnMd).Disabled(!ok).Clicked() && ok {
				f.busy, f.err = true, ""
				preset, plan, key := f.preset, f.plan, f.key
				go func() {
					_, err := pa.AddProvider(context.Background(), preset, plan, key)
					p.App.Update(func() {
						f.busy = false
						if err != nil {
							f.err = nui.ErrText(err)
							return
						}
						f.key, f.preset, f.plan = "", "", ""
						p.App.Toast(nui.T("Added to the pool"))
						p.App.Refresh()
					})
				}()
			}
		})
		_ = k
	})
}

// keyEdit is the Change key sheet.
var keyEdit struct {
	open                 bool
	provider, label, key string
}

func keyEditDialog(c *ui.Context, p *nui.Page) {
	if !keyEdit.open {
		return
	}
	ed, ok := p.App.Backend().Source().(client.AccountEditor)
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
			keyEdit.open = false
			p.App.Do(func(ctx context.Context, _ client.Source) error { return ed.SetProviderKey(ctx, prov, key) }, nil)
		}
	})
}
