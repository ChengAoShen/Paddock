package devices

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The pool shared on the local network and borrowed through it
// (internal/poollend): on Devices › Machines, as everything about the
// machines is (it was in Settings › Network & privacy).

// lanForm is the sharing rows' own state: the code shown, the code being
// pasted, what is running.
type lanForm struct {
	offer *client.LANOffer
	code  string
	busy  string
	msg   string
}

const lanKey = "devices:poollend"

// lanDo runs one sharing action off the main thread, then reads the
// sharing state again.
func lanDo(p *nui.Page, f *lanForm, what string, fn func(ctx context.Context, ls client.QuotaRoutingAPI) error, done ...func(error)) {
	ls, ok := p.App.Backend().Source().(client.QuotaRoutingAPI)
	if !ok {
		return
	}
	f.busy, f.msg = what, ""
	p.App.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		err := fn(ctx, ls)
		cancel()
		p.App.Update(func() {
			f.busy = ""
			if err != nil {
				f.msg = nui.ErrText(err)
			}
			for _, d := range done {
				d(err)
			}
			p.App.Reload(lanKey)
		})
	})
}

// shareRows are the pool shared on the local network (internal/poollend):
// the switch and, while on, where the Hub listens, a code to add a
// machine and the machines that may use the pool, each with its use, its
// daily limits and Remove; then the pools of other machines this one
// uses, and a code to join one.
func shareRows(c *ui.Context, p *nui.Page, st *state, sh *client.PoolLend) {
	f := &st.lan
	nui.SettingRowTip(c, nui.T("Share subscriptions on the local network"),
		"", nui.T("Paddock on machines you add here uses this pool through this machine; the keys never leave it."), func() {
			on := nui.Chosen(p.App, "lan:on", sh.On)
			if nui.Toggle(c, &on).Label(nui.T("Share subscriptions on the local network")).Disabled(f.busy != "").Changed() {
				lanDo(p, f, "switch", func(ctx context.Context, ls client.QuotaRoutingAPI) error {
					if !on {
						f.offer = nil
					}
					return ls.SetPoolLend(ctx, on)
				}, nui.Choose(p.App, "lan:on", !on, on))
			}
		})
	if pr := sh.Problem; pr != nil && f.busy == "" {
		ui.Row(c).Padding(0, 14, 10, 14).Children(func() { nui.ErrorText(c, problemText(pr)) })
	}
	if sh.On {
		sharing(c, p, f, sh)
	}
	borrowing(c, p, f, sh)
	if f.msg != "" {
		ui.Row(c).Padding(0, 14, 10, 14).Children(func() { nui.ErrorText(c, f.msg) })
	}
}

// lanSection is the Local network section of Devices › Machines: the
// pool shared on it and borrowed through it. None for a Hub from before
// sharing, or one not answering: no rows that do nothing.
func lanSection(c *ui.Context, p *nui.Page, st *state) {
	if _, ok := p.App.Backend().Source().(client.QuotaRoutingAPI); !ok {
		return
	}
	d := nui.Load(p.App, lanKey, func(ctx context.Context, s client.Source) (*client.PoolLend, error) {
		ls, ok := s.(client.QuotaRoutingAPI)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return ls.PoolLend(ctx)
	})
	if !d.Ready || d.Value == nil {
		return
	}
	ui.Column(c).Margin(22, 0, 0, 0).Children(func() {
		nui.SectLabel(c, nui.T("Local network")).Margin(4, 0, 8, 0)
		nui.CardList(c, func() { shareRows(c, p, st, d.Value) })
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
func sharing(c *ui.Context, p *nui.Page, f *lanForm, sh *client.PoolLend) {
	k := nui.Tok(c)
	ui.Column(c).Padding(8, 14, 10, 14).Gap(4).Children(func() {
		where := nui.T("Waiting for this machine's Hub to listen")
		if sh.Listening && len(sh.Addrs) > 0 {
			where = nui.T("Listening on {0}", sh.Addrs[0])
		}
		nui.Faint(c, where)
		nui.Faint(c, nui.T("Sharing a subscription beyond its owner may be against the provider's terms."))
	})
	nui.SettingRow(c, nui.T("Add a machine"), nui.T("On the other machine, paste the code on its Devices page."), func() {
		if nui.Btn(c, nui.T("Show a code"), "", nui.BtnDefault, nui.BtnSm).Disabled(f.busy != "" || !sh.Listening).Clicked() {
			lanDo(p, f, "offer", func(ctx context.Context, ls client.QuotaRoutingAPI) error {
				o, err := ls.LANOffer(ctx)
				if err == nil {
					p.App.Update(func() { f.offer = o })
				}
				return err
			})
		}
	})
	if o := f.offer; o != nil && time.Now().Before(o.Expires) {
		ui.Column(c).Padding(8, 14, 12, 14).Gap(6).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, o.Code).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text).Selectable().Grow(1).Shrink(1).MinWidth(0)
				if nui.Btn(c, nui.T("Copy"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					c.Services().WriteClipboard(o.Code)
					p.App.Toast(nui.T("Copied"))
				}
			})
			nui.Faint(c, nui.T("Works once, expires {0}", o.Expires.Local().Format("15:04")))
		})
	}
	if len(sh.Peers) == 0 {
		ui.Row(c).Padding(0, 14, 12, 14).Children(func() { nui.Faint(c, nui.T("No machine uses this pool yet.")) })
	}
	for _, peer := range sh.Peers {
		peerRows(c.Key(peer.ID), p, f, peer)
	}
}

// requestLimits and tokenLimits are the daily limits offered (0: none).
var (
	requestLimits = []int{0, 100, 500, 2000}
	tokenLimits   = []int64{0, 1_000_000, 5_000_000, 20_000_000}
)

// peerRows are one machine that may borrow the pool: what it used today
// and in all, Remove, and its daily limits.
func peerRows(c *ui.Context, p *nui.Page, f *lanForm, peer client.LANPeer) {
	used := nui.T("Today {0} requests, {1} tokens · {2} requests in all", peer.Today.Requests,
		nui.TokensText(peer.Today.TokensIn+peer.Today.TokensOut), peer.Total.Requests)
	nui.SettingRow(c, peer.Name, used, func() {
		if nui.Btn(c, nui.T("Remove"), "", nui.BtnDefault, nui.BtnSm).Disabled(f.busy != "").Clicked() {
			lanDo(p, f, "remove", func(ctx context.Context, ls client.QuotaRoutingAPI) error { return ls.RemovePeer(ctx, peer.ID) })
		}
	})
	ui.Row(c).Padding(0, 14, 10, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		nui.Faint(c, nui.T("A day at most"))
		ui.Spacer(c)
		// One value for both limits: a limit just set shows, and is kept by
		// the save of the other, while its own save runs (nui.Chosen).
		limKey := "lan:limits:" + peer.ID
		lim := nui.Chosen(p.App, limKey, peer.Limits)
		req := strconv.Itoa(lim.RequestsDay)
		var ropts []nui.Option
		for _, n := range requestLimits {
			label := nui.T("No request limit")
			if n > 0 {
				label = nui.T("{0} requests", n)
			}
			ropts = append(ropts, nui.Option{Value: strconv.Itoa(n), Label: label})
		}
		if !hasOpt(ropts, req) {
			ropts = append(ropts, nui.Option{Value: req, Label: nui.T("{0} requests", req)})
		}
		if nui.Dropdown(c.Key("req"), &req, ropts, nui.DropdownOpts{}).Changed() {
			n, _ := strconv.Atoi(req)
			l := lim
			l.RequestsDay = n
			lim = l
			lanDo(p, f, "limits", func(ctx context.Context, ls client.QuotaRoutingAPI) error { return ls.SetPeerLimits(ctx, peer.ID, l) },
				nui.Choose(p.App, limKey, peer.Limits, l))
		}
		tok := strconv.FormatInt(lim.TokensDay, 10)
		var topts []nui.Option
		for _, n := range tokenLimits {
			label := nui.T("No token limit")
			if n > 0 {
				label = nui.T("{0} tokens", nui.TokensText(n))
			}
			topts = append(topts, nui.Option{Value: strconv.FormatInt(n, 10), Label: label})
		}
		if !hasOpt(topts, tok) {
			n, _ := strconv.ParseInt(tok, 10, 64)
			topts = append(topts, nui.Option{Value: tok, Label: nui.T("{0} tokens", nui.TokensText(n))})
		}
		if nui.Dropdown(c.Key("tok"), &tok, topts, nui.DropdownOpts{}).Changed() {
			n, _ := strconv.ParseInt(tok, 10, 64)
			l := lim
			l.TokensDay = n
			lanDo(p, f, "limits", func(ctx context.Context, ls client.QuotaRoutingAPI) error { return ls.SetPeerLimits(ctx, peer.ID, l) },
				nui.Choose(p.App, limKey, peer.Limits, l))
		}
	})
}

func hasOpt(opts []nui.Option, v string) bool {
	for _, o := range opts {
		if o.Value == v {
			return true
		}
	}
	return false
}

// borrowing is the pools of other machines this one uses, and joining one.
func borrowing(c *ui.Context, p *nui.Page, f *lanForm, sh *client.PoolLend) {
	nui.SettingRowTip(c, nui.T("Use another machine's pool"), "", nui.T("Its subscriptions are used after this machine's own."), nil)
	ui.Row(c).Padding(0, 14, 12, 14).Gap(8).AlignItems(ui.Center).Children(func() {
		nui.TextBox(c, &f.code, nui.T("Paste the code the other machine shows")).FontSize(nui.FSSm).Grow(1).MinWidth(0)
		code := strings.TrimSpace(f.code)
		if nui.Btn(c, nui.T("Join"), "", nui.BtnDefault, nui.BtnSm).Disabled(code == "" || f.busy != "").Clicked() {
			lanDo(p, f, "join", func(ctx context.Context, ls client.QuotaRoutingAPI) error {
				err := ls.JoinPool(ctx, code)
				if err == nil {
					p.App.Update(func() { f.code = "" })
				}
				return err
			})
		}
	})
	for _, s := range sh.Sources {
		sub := nui.T("{0} models", s.Models)
		nui.SettingRow(c.Key(s.ID), nui.T("From {0}", s.Name), sub, func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				first := nui.Chosen(p.App, "lan:first:"+s.ID, s.First)
				nui.Faint(c, nui.T("Before this machine's own"))
				if nui.Toggle(c, &first).Label(nui.T("Before this machine's own")).Disabled(f.busy != "").Changed() {
					lanDo(p, f, "order", func(ctx context.Context, ls client.QuotaRoutingAPI) error { return ls.SetSourceFirst(ctx, s.ID, first) },
						nui.Choose(p.App, "lan:first:"+s.ID, !first, first))
				}
				if nui.Btn(c, nui.T("Remove"), "", nui.BtnDefault, nui.BtnSm).Disabled(f.busy != "").Clicked() {
					lanDo(p, f, "leave", func(ctx context.Context, ls client.QuotaRoutingAPI) error { return ls.LeavePool(ctx, s.ID) })
				}
			})
		})
	}
}
