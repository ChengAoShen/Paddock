// Package quotas is the native Subscriptions & quotas page (frontend/src/
// pages/quotas.tsx): one pool of subscriptions, coding plans and API keys;
// each card shows its windows, how much is used and when it resets, and
// whether it is resting.
package quotas

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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

// state is what the page keeps between visits.
type state struct {
	filter  *ui.Signal[string]
	reading *ui.Signal[bool] // the Refresh button's read runs
}

func stateOf(a *nui.App) *state {
	return nui.StateOf(a, "pages.quotas", func() *state { return &state{ui.NewSignal("all"), ui.NewSignal(false)} })
}

// page is the page while it shows.
type page struct {
	*nui.Page
	*state
	marked *ui.Signal[string] // the account the page was opened on (?account=<id>), for a moment
}

// highlightFor is how long the account opened by ?account= is marked.
const highlightFor = 1800 * time.Millisecond

func (p *page) full() bool { return nui.Can(p.Workspace(), "full") }

// some follows a yes or no of the workspace.
func some(p *page, of func(w *client.Workspace) bool) func() bool { return nui.Pick(p.Page, of).Get }

func view(np *nui.Page) {
	p := &page{Page: np, state: stateOf(np.App), marked: ui.NewSignal("")}
	nui.WatchUsage(np) // read every 5 minutes while on screen; at once when old
	c := ui.Current()
	ui.Watch(func() string { return p.Query("account") }, func(id, _ string) {
		p.marked.Set(id)
		if id != "" {
			ui.OnCleanup(c.After(highlightFor, func() { p.marked.Set("") }))
		}
	})
	gap := float32(16)
	if p.Phone {
		gap = 12
	}
	ui.Column().Style(s.Gap(gap)).Children(func() {
		ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, func() {
			addSheet(p) // add.go
			if p.Phone {
				p.phoneHead()
				p.whose()
				p.poolStats(false)
				p.orEmpty(p.cards)
				p.otherMachines() // pool.go
				return
			}
			p.head()
			p.controlRow()
			p.summaryCard() // summary.go
			p.notices()
			p.orEmpty(func() {
				ui.Show(p.full, p.turns)
				p.cards()
			})
			p.otherMachines()
		})
	})
}

// orEmpty shows list, or that there is no account yet.
func (p *page) orEmpty(list func()) {
	ui.Show(some(p, func(w *client.Workspace) bool { return len(w.Accounts) == 0 && len(ownsOf(w, p.filter.Get())) == 0 }), func() {
		nui.Empty(nui.T("No accounts"), func() {
			ui.Text(nui.T("Signed-in subscriptions show up here on their own")).Style(s.TextAlign(s.Center))
		})
	}, list)
}

// whose says whose pool it is (one, on the Hub, whichever machine shows
// it), and that changing it needs full permission there.
func (p *page) whose() {
	k := nui.Tok()
	hub := nui.Pick(p.Page, func(w *client.Workspace) string { return w.Hub.Name })
	nui.ShownLine(func() string {
		if hub.Get() == "" {
			return ""
		}
		return nui.T("{0}'s pool, shared by every machine", hub.Get())
	}, nil, s.FontSize(nui.FSSm), s.TextColor(k.Text2))
	nui.ShownLine(func() string {
		if p.full() {
			return ""
		}
		return nui.T("Managing subscriptions needs full permission on {0}", hub.Get())
	}, nil, s.FontSize(nui.FSSm), s.TextColor(k.Text3))
}

// head is the page's head (SPEC §6): the title and whose pool; Import… and
// Add subscription at its end. How many accounts is the figures' row's (10
// 个订阅账号 over 10 账号 said it twice).
func (p *page) head() {
	nui.PageHeadTip(nui.T("Quotas"), nui.T("All your subscriptions and keys in one pool. When one runs out, the next takes over."), func() { ui.Column().Style(s.Gap(2)).Children(p.whose) }, func() {
		ui.Show(p.full, func() {
			p.importButton() // import_external.go
			nui.Btn(nui.T("Add subscription"), "plus", nui.BtnPrimary, nui.BtnMd).Style(s.NoShrink(true)).OnClick(func() { p.Go(p.Route.Path() + "?add=1") })
		})
	}).Style(s.NoShrink(true), s.Margin(4, 0, 0, 0))
}

// phoneHead: adding is a button of the page's first row, beside its own
// title (not of the system's bar: see the Board). The sheet shows over the
// page: it is no page of the stack to go back from.
func (p *page) phoneHead() {
	ui.Row().Style(s.Gap(8)).Children(func() {
		nui.LeadChip(p.Page)
		nui.PhoneTitle(p.Page, nui.T("Quotas"))
		ui.Spacer()
		nui.IconBtn("sync", nui.T("Refresh"), 16).Style(s.Width(30), s.Height(30)).Disabled(p.reading).OnClick(p.refresh)
		ui.Show(p.full, func() {
			nui.Btn(nui.T("Add"), "plus", nui.BtnPrimary, nui.BtnSm).Label(nui.T("Add subscription")).OnClick(func() { p.Replace(p.Route.Path() + "?add=1") })
		})
	})
}

// refresh is the Refresh button: the Hub reads every account's usage now,
// and the page is read again as the answers come.
func (p *page) refresh() {
	a, st := p.App, p.state
	r, ok := a.Backend().Source().(client.UsageRefresher)
	if st.reading.Peek() {
		return
	}
	if !ok {
		a.Refresh() // the sample, an older Hub: what it has, again
		return
	}
	st.reading.Set(true)
	a.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err := r.RefreshUsageNow(ctx)
		cancel()
		a.Update(func() {
			if err != nil {
				st.reading.Set(false)
				a.Toast(nui.ErrText(err))
				return
			}
			a.Refresh()
			for _, d := range []time.Duration{3 * time.Second, 8 * time.Second, 20 * time.Second} {
				time.AfterFunc(d, func() { a.Update(a.Refresh) })
			}
			time.AfterFunc(8*time.Second, func() { a.Update(func() { st.reading.Set(false) }) })
		})
	})
}

// controlRow is the line under the head: the pool's figures at the left
// (SPEC §6: accounts · available · resting · tokens today · at API
// prices), the type filter and Refresh at the right end; they wrap when
// narrow.
func (p *page) controlRow() {
	ui.Row().Style(s.NoShrink(true), s.Wrap(true), s.Align(s.Center), s.Gap(12)).Children(func() {
		p.poolStats(true)
		ui.Spacer()
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			nui.Dropdown(p.filter, nui.PickList(p.Page, func(w *client.Workspace) []nui.Option {
				var opts []nui.Option
				for _, f := range filters {
					if f[0] == "all" || slices.ContainsFunc(w.Accounts, func(a client.Account) bool { return a.Category == f[0] }) {
						opts = append(opts, nui.Option{Value: f[0], Label: nui.T(f[1])})
					}
				}
				return opts
			}), nui.DropdownOpts{Label: nui.T("Type")}, nil)
			nui.Btn(nui.T("Refresh"), "sync", nui.BtnDefault, nui.BtnMd).Style(s.NoShrink(true)).Label(func() string {
				if p.reading.Get() {
					return nui.T("Reading usage…")
				}
				return nui.T("Refresh")
			}).Disabled(p.reading).Tooltip(nui.T("Read every account's usage again now")).OnClick(p.refresh)
		})
	})
}

// poolStats is the pool's figures in a line: how many accounts, how many
// available and resting, today's tokens and, pay, what they come to at
// API prices (a subscription's are not billed so: not "pay-as-you-go").
func (p *page) poolStats(pay bool) {
	k := nui.Tok()
	resting := func(w *client.Workspace) int {
		n := 0
		for _, a := range w.Accounts {
			if quotaview.Resting(a) {
				n++
			}
		}
		return n
	}
	stat := func(label string, of func(w *client.Workspace) string, look ...s.Attr) {
		ui.Row().Style(s.NoShrink(true), s.Gap(5), s.Align(s.Center)).Children(func() {
			ui.Text(nui.Pick(p.Page, of)).Style(s.FontSize(nui.FSSm), s.FontWeight(s.Bold), s.TextColor(k.Text), s.SingleLine(true), s.Of(look...))
			ui.Text(label).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
		})
	}
	ui.Row().Style(s.Gap(18), s.Wrap(true), s.MinWidth(0)).Children(func() {
		stat(nui.T("Accounts"), func(w *client.Workspace) string { return strconv.Itoa(len(w.Accounts)) })
		stat(nui.T("Available"), func(w *client.Workspace) string { return strconv.Itoa(len(w.Accounts) - resting(w)) })
		stat(nui.T("Resting"), func(w *client.Workspace) string { return strconv.Itoa(resting(w)) },
			s.When(some(p, func(w *client.Workspace) bool { return resting(w) > 0 }), s.TextColor(k.OrangeFG)))
		stat(nui.T("Tokens today"), func(w *client.Workspace) string {
			n := int64(0)
			for _, a := range w.Accounts {
				n += a.TokensIn + a.TokensOut
			}
			return quotaview.Tokens(n)
		})
		if pay {
			ui.Show(some(p, func(w *client.Workspace) bool { return w.CostUSD > 0 || w.CostCNY > 0 }), func() {
				stat(nui.T("At API prices"), func(w *client.Workspace) string { return quotaview.Money(w.CostUSD, w.CostCNY) })
			})
		}
	})
}

// notices are what the Hub says of the gateway.
func (p *page) notices() {
	list := nui.PickList(p.Page, func(w *client.Workspace) []string {
		return slices.DeleteFunc(slices.Clone(w.Notices), func(n string) bool { return !strings.Contains(strings.ToLower(n), "gateway") })
	})
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.For(list, func(n string) string { return n }, func(n string) { nui.Notice(n) })
		})
	})
}

// ── How the accounts take turns ─────────────────────────────

// turns is one tidy block under the control row.
func (p *page) turns() {
	ui.Show(func() bool { return p.failover() != "" || len(p.shared()) > 0 }, func() {
		ui.Column().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			p.failoverNote()
			p.orderRow()
		})
	})
}

// failover says that switching to the next account on a failure was
// narrowed or turned off (a setting the Routing page had; the order is the
// one place for how accounts take turns now), "" when it was not.
func (p *page) failover() string {
	switch p.Workspace().Failover {
	case "off":
		return nui.T("Switching to the next account when one fails is off.")
	case "quota":
		return nui.T("The next account is used only when one is out of quota, not on other failures.")
	}
	return ""
}

// failoverNote is failover's line, and a button back to the default.
func (p *page) failoverNote() {
	ui.Show(func() bool { return p.failover() != "" }, func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(p.failover).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().OrangeFG), s.MinWidth(0))
			nui.Btn(nui.T("Switch on any failure"), "", nui.BtnDefault, nui.BtnSm).Style(s.NoShrink(true)).OnClick(func() {
				p.App.Do(func(ctx context.Context, src client.Source) error {
					fs, ok := src.(client.FailoverSetter)
					if !ok {
						return client.ErrUnsupported
					}
					return fs.SetFailover(ctx, "on")
				}, nil)
			})
		})
	})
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

// provider is a subscription with several accounts, and how they take turns.
type provider struct {
	id, label, strategy string
	n                   int
}

// shared are the subscriptions whose accounts take turns.
func (p *page) shared() []provider {
	if _, ok := p.App.Backend().Source().(client.StrategySetter); !ok {
		return nil
	}
	var list []provider
	for _, a := range p.Workspace().Accounts {
		i := slices.IndexFunc(list, func(x provider) bool { return x.id == a.Provider })
		if i < 0 {
			x := provider{id: a.Provider, label: a.Provider, strategy: a.Strategy}
			switch a.Kind {
			case "codex":
				x.label = "ChatGPT"
			case "claude":
				x.label = "Claude"
			case "copilot":
				x.label = "Copilot"
			case "antigravity":
				x.label = "Antigravity"
			}
			if x.strategy == "smart" {
				x.strategy = ""
			}
			i, list = len(list), append(list, x)
		}
		list[i].n++
	}
	return slices.DeleteFunc(list, func(x provider) bool { return x.n < 2 })
}

// orderRow picks, for each subscription with several accounts, how they
// take turns: one quiet line, "Account order" and a control per
// subscription with its name in it. The controls are one width, so when
// they wrap the second line lines up under the first.
func (p *page) orderRow() {
	var opts []nui.Option
	for _, x := range strategies {
		opts = append(opts, nui.Option{Value: x[0], Label: nui.T(x[1])})
	}
	ui.Show(func() bool { return len(p.shared()) > 0 }, func() {
		ui.Row().Style(s.Gap(12), s.Align(s.Start), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Height(28), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text(nui.T("Account order")).Style(s.FontSize(nui.FSXs), s.FontWeight(600), s.TextColor(nui.Tok().Text3), s.SingleLine(true))
			})
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.For(p.shared, func(x provider) string { return x.id }, func(x provider) {
					strategy := func() string {
						if i := slices.IndexFunc(p.shared(), func(y provider) bool { return y.id == x.id }); i >= 0 {
							return p.shared()[i].strategy
						}
						return ""
					}
					nui.Dropdown(strategy, opts, nui.DropdownOpts{Label: x.label, Placeholder: nui.T("Least used first"), Small: true, Width: orderW}, func(v string) {
						p.App.Do(func(ctx context.Context, src client.Source) error {
							return src.(client.StrategySetter).SetStrategy(ctx, x.id, v)
						}, nil)
					}).Style(s.MaxWidth(orderW), s.Justify(s.Start)).Tooltip(nui.T("{0}: {1} accounts take turns", x.label, x.n))
				})
			})
		})
	})
}
