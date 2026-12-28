package devices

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
)

// The pool shared on the local network and borrowed through it
// (internal/poollend): on Devices › Machines, as everything about the
// machines is (it was in Settings › Network & privacy).

const lanKey = "devices:poollend"

// lan is the section while it shows: the sharing as the Hub says it, the
// code shown, the code being pasted, what is running.
type lan struct {
	p     *nui.Page
	at    *nui.Loaded[*client.PoolLend]
	offer *ui.Signal[*client.LANOffer]
	code  *ui.Signal[string]
	busy  *ui.Signal[bool]
	msg   *ui.Signal[string]
}

// do runs one sharing action off the main thread, then reads the sharing
// again; done gets how it went first.
func (l *lan) do(fn func(ctx context.Context, api client.QuotaRoutingAPI) error, done func(error)) {
	api, ok := l.p.App.Backend().Source().(client.QuotaRoutingAPI)
	if !ok {
		return
	}
	l.busy.Set(true)
	l.msg.Set("")
	l.p.App.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		err := fn(ctx, api)
		cancel()
		l.p.App.Update(func() {
			l.busy.Set(false)
			if err != nil {
				l.msg.Set(nui.ErrText(err))
			}
			if done != nil {
				done(err)
			}
			l.p.App.Reload(lanKey)
		})
	})
}

func (l *lan) get() client.PoolLend {
	if v := l.at.Value(); v != nil {
		return *v
	}
	return client.PoolLend{}
}

// sidePad is what a row of the section keeps from the card's sides, as
// nui.SettingRow does: one left and one right edge down the card.
const sidePad = 14

// lanSection is the Local network section of Devices › Machines: the
// pool shared on it and borrowed through it. None for a Hub from before
// sharing, or one not answering: no rows that do nothing.
//
// In it: the switch and, while on, where the Hub listens, a code to add a
// machine and the machines that may use the pool, each with its use, its
// daily limits and Remove; then the pools of other machines this one
// uses, and a code to join one.
func lanSection(p *nui.Page) {
	if _, ok := p.App.Backend().Source().(client.QuotaRoutingAPI); !ok {
		return
	}
	l := &lan{p: p, offer: ui.NewSignal[*client.LANOffer](nil), code: ui.NewSignal(""), busy: ui.NewSignal(false), msg: ui.NewSignal("")}
	l.at = nui.Load(p, lanKey, func(ctx context.Context, src client.Source) (*client.PoolLend, error) {
		api, ok := src.(client.QuotaRoutingAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return api.PoolLend(ctx)
	})
	ui.Show(func() bool { return l.at.Value() != nil }, func() {
		section(func() {
			sectHead(nui.T("Local network"))
			nui.CardList(func() {
				label := nui.T("Share subscriptions on the local network")
				nui.SettingRowTip(label, "", nui.T("Paddock on machines you add here uses this pool through this machine; the keys never leave it."), func() {
					nui.Toggle(func() bool { return nui.Chosen(p.App, "lan:on", l.get().On) }, func(on bool) {
						if !on {
							l.offer.Set(nil)
						}
						l.do(func(ctx context.Context, api client.QuotaRoutingAPI) error { return api.SetPoolLend(ctx, on) }, nui.Choose(p.App, "lan:on", !on, on))
					}).Label(label).Disabled(l.busy)
				})
				l.errRow(func() string {
					if pr := l.get().Problem; pr != nil && !l.busy.Get() {
						return problemText(pr)
					}
					return ""
				})
				ui.Show(func() bool { return l.get().On }, l.sharing)
				l.borrowing()
				l.errRow(l.msg.Get)
			})
		})
	})
}

func (l *lan) errRow(text func() string) {
	ui.Show(func() bool { return text() != "" }, func() {
		ui.Row().Style(s.Padding(10, sidePad)).Children(func() { nui.ErrorText(text) })
	})
}

// problemText is why the Hub does not share, in a sentence.
func problemText(pr *client.LANProblem) string {
	if pr.InUse && pr.Port > 0 {
		return nui.T("Port {0} is used by another program; sharing did not start", strconv.Itoa(pr.Port))
	}
	return nui.T("Sharing stopped: {0}", pr.Error)
}

// sharing is what shows while the switch is on.
func (l *lan) sharing() {
	k, p, clip := nui.Tok(), l.p, ui.Current().Clipboard()
	ui.Column().Style(s.Padding(8, sidePad, 10, sidePad), s.Gap(4)).Children(func() {
		nui.Faint(func() string {
			if at := l.get(); at.Listening && len(at.Addrs) > 0 {
				return nui.T("Listening on {0}", at.Addrs[0])
			}
			return nui.T("Waiting for this machine's Hub to listen")
		})
		nui.Faint(nui.T("Sharing a subscription beyond its owner may be against the provider's terms."))
	})
	nui.SettingRow(nui.T("Lend the quota to another machine"), nui.T("On the other machine, paste the code on its Devices page."), func() {
		nui.Btn(nui.T("Show a code"), "", nui.BtnDefault, nui.BtnSm).Disabled(func() bool { return l.busy.Get() || !l.get().Listening }).OnClick(func() {
			var offer *client.LANOffer
			l.do(func(ctx context.Context, api client.QuotaRoutingAPI) (err error) {
				offer, err = api.LANOffer(ctx)
				return err
			}, func(err error) {
				if err == nil {
					l.offer.Set(offer)
				}
			})
		})
	})
	c := ui.Current()
	ui.Watch(l.offer.Get, func(o, _ *client.LANOffer) { // gone as it expires
		if o != nil {
			ui.OnCleanup(c.After(max(time.Until(o.Expires), 0), func() { l.offer.Set(nil) }))
		}
	})
	ui.DynamicOn(l.offer.Get, func(o *client.LANOffer) {
		if o == nil {
			return
		}
		ui.Column().Style(s.Padding(10, sidePad), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(o.Code).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Selectable()
				nui.Btn(nui.T("Copy"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() {
					clip.SetText(o.Code)
					p.App.Toast(nui.T("Copied"))
				})
			})
			nui.Faint(nui.T("Works once, expires {0}", o.Expires.Local().Format("15:04")))
		})
	})
	peers := func() []client.LANPeer { return l.get().Peers }
	ui.Show(func() bool { return len(peers()) == 0 }, func() {
		ui.Row().Style(s.Padding(10, sidePad)).Children(func() { nui.Faint(nui.T("No machine uses this pool yet.")) })
	})
	ui.For(peers, func(x client.LANPeer) string { return x.ID }, l.peer)
}

// requestLimits and tokenLimits are the daily limits offered (0: none).
var (
	requestLimits = []int64{0, 100, 500, 2000}
	tokenLimits   = []int64{0, 1_000_000, 5_000_000, 20_000_000}
)

// peer is one machine that may borrow the pool: what it used today and in
// all, its daily limits and Remove.
func (l *lan) peer(x client.LANPeer) {
	used := nui.T("Today {0} requests, {1} tokens · {2} requests in all", x.Today.Requests,
		nui.TokensText(x.Today.TokensIn+x.Today.TokensOut), x.Total.Requests)
	// One value for both limits: a limit just set shows, and is kept by the
	// save of the other, while its own save runs (nui.Chosen).
	key := "lan:limits:" + x.ID
	now := func() client.LANLimits { return nui.Chosen(l.p.App, key, x.Limits) }
	set := func(fn func(v *client.LANLimits)) {
		v := now()
		fn(&v)
		l.do(func(ctx context.Context, api client.QuotaRoutingAPI) error { return api.SetPeerLimits(ctx, x.ID, v) }, nui.Choose(l.p.App, key, x.Limits, v))
	}
	limits := func() {
		limit(func() int64 { return int64(now().RequestsDay) }, requestLimits, nui.T("No request limit"),
			func(n int64) string { return nui.T("{0} requests a day", n) }, func(n int64) { set(func(v *client.LANLimits) { v.RequestsDay = int(n) }) })
		limit(func() int64 { return now().TokensDay }, tokenLimits, nui.T("No token limit"),
			func(n int64) string { return nui.T("{0} tokens a day", nui.TokensText(n)) }, func(n int64) { set(func(v *client.LANLimits) { v.TokensDay = n }) })
	}
	remove := func() {
		nui.Btn(nui.T("Remove"), "", nui.BtnDefault, nui.BtnSm).Disabled(l.busy).OnClick(func() {
			l.do(func(ctx context.Context, api client.QuotaRoutingAPI) error { return api.RemovePeer(ctx, x.ID) }, nil)
		})
	}
	// On one line where there is room; else the limits go under it.
	size := ui.Current().Size()
	ui.Show(func() bool { return size.Get().Width >= 1100 }, func() {
		nui.SettingRow(x.Name, used, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() { limits(); remove() })
		})
	}, func() {
		ui.Column().Children(func() {
			nui.SettingRow(x.Name, used, remove)
			ui.Row().Style(s.Padding(0, sidePad, 10, sidePad), s.Gap(8), s.Align(s.Center)).Children(limits)
		})
	})
}

// limit is a daily limit's choice, in a field: its edge shows, on the line
// of the buttons above and under it.
func limit(at func() int64, offered []int64, none string, say func(int64) string, set func(int64)) {
	nui.Dropdown(func() string { return strconv.FormatInt(at(), 10) }, func() []nui.Option {
		list := offered
		if v := at(); !slices.Contains(list, v) {
			list = append(slices.Clone(list), v)
		}
		var out []nui.Option
		for _, n := range list {
			o := nui.Option{Value: strconv.FormatInt(n, 10), Label: none}
			if n > 0 {
				o.Label = say(n)
			}
			out = append(out, o)
		}
		return out
	}, nui.DropdownOpts{Small: true, Field: true, Width: 148}, func(v string) {
		n, _ := strconv.ParseInt(v, 10, 64)
		set(n)
	}).Style(s.NoShrink(true))
}

// borrowing is the pools of other machines this one uses, and joining one.
func (l *lan) borrowing() {
	code := func() string { return strings.TrimSpace(l.code.Get()) }
	ui.Column().Children(func() {
		nui.SettingRowTip(nui.T("Use another machine's pool"), "", nui.T("Its subscriptions are used after this machine's own."), nil)
		ui.Row().Style(s.Padding(0, sidePad, 12, sidePad), s.Gap(8), s.Align(s.Center)).Children(func() {
			nui.TextBox(l.code, nui.T("Paste the code the other machine shows")).Style(s.FontSize(nui.FSSm), s.Grow(1), s.MinWidth(0))
			nui.Btn(nui.T("Join"), "", nui.BtnDefault, nui.BtnSm).Disabled(func() bool { return code() == "" || l.busy.Get() }).OnClick(func() {
				c := code()
				l.do(func(ctx context.Context, api client.QuotaRoutingAPI) error { return api.JoinPool(ctx, c) }, func(err error) {
					if err == nil {
						l.code.Set("")
					}
				})
			})
		})
	})
	ui.For(func() []client.LANSource { return l.get().Sources }, func(x client.LANSource) string { return x.ID }, func(x client.LANSource) {
		key, label := "lan:first:"+x.ID, nui.T("Before this machine's own")
		nui.SettingRow(nui.T("From {0}", x.Name), nui.T("{0} models", x.Models), func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				nui.Faint(label)
				nui.Toggle(func() bool { return nui.Chosen(l.p.App, key, x.First) }, func(first bool) {
					l.do(func(ctx context.Context, api client.QuotaRoutingAPI) error {
						return api.SetSourceFirst(ctx, x.ID, first)
					}, nui.Choose(l.p.App, key, !first, first))
				}).Label(label).Disabled(l.busy)
				nui.Btn(nui.T("Remove"), "", nui.BtnDefault, nui.BtnSm).Disabled(l.busy).OnClick(func() {
					l.do(func(ctx context.Context, api client.QuotaRoutingAPI) error { return api.LeavePool(ctx, x.ID) }, nil)
				})
			})
		})
	})
}
