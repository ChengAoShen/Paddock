package settings

import (
	"context"
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// proxy is this machine's proxy being edited.
type proxy struct {
	p       *page
	mode    *ui.Signal[string]
	url     *ui.Signal[string] // as shown: its password hidden
	noProxy *ui.Signal[string]
	saved   string // the saved address, with its password
	msg     *ui.Signal[string]
	testing *ui.Signal[bool]
	results *ui.Signal[[]client.ProxyResult]
}

const proxyKey = "settings:proxy"

// network is this machine's network proxy: every connection Paddock makes
// from here to the internet follows it (internal/netproxy), new ones at
// once; Paddock's own links (the Hub, local network, SSH) never use it.
// Desktop only: a phone's connections go its system's way.
func (p *page) network() {
	if pf := p.App.Platform(); pf.Phone || pf.Browser {
		return
	}
	set, err := client.LoadProxy()
	f := &proxy{p: p, mode: ui.NewSignal(set.Mode), url: ui.NewSignal(client.RedactProxy(set.URL)), noProxy: ui.NewSignal(strings.Join(set.NoProxy, ", ")),
		saved: set.URL, msg: ui.NewSignal(""), testing: ui.NewSignal(false), results: ui.NewSignalFunc([]client.ProxyResult(nil), nil)}
	if err != nil {
		f.msg = ui.NewSignal(nui.ErrText(err))
	}
	d := nui.Load(p.Page, proxyKey, func(context.Context, client.Source) (client.ProxyStatus, error) { return client.ProxyNow(), nil })
	group("", func() {
		p.wideRow(nui.T("Network proxy"), func() string { return proxyStatus(d.Get()) }, func() {
			nui.Seg(f.mode.Get, nui.Opts(client.ProxySystem, nui.T("Follow the system"), client.ProxyOff, nui.T("None"), client.ProxyCustom, nui.T("Custom")), func(mode string) {
				f.mode.Set(mode)
				f.msg.Set("")
				if mode != client.ProxyCustom || f.saved != "" {
					f.save()
				}
			})
		})
		ui.Show(func() bool { return f.mode.Get() == client.ProxyCustom }, f.custom)
		nui.SettingRow(nui.T("Test the connection"), "", func() {
			nui.Btn(nui.T("Test"), "", nui.BtnDefault, nui.BtnSm).Disabled(f.testing).OnClick(f.test)
		})
		ui.Show(func() bool { return len(f.results.Get()) > 0 }, func() {
			ui.Column().Style(s.Padding(8, 14, 10, 14), s.Gap(2)).Children(func() {
				ui.For(f.results, func(r client.ProxyResult) string { return r.URL }, proxyResult)
			})
		})
	})
	ui.Show(func() bool { return f.msg.Get() != "" }, func() { nui.ErrorText(f.msg).Style(s.Margin(8, 0, 0, 0)) })
	ui.Show(func() bool { return p.App.Settings().Source == "hub" }, func() {
		nui.Faint(nui.T("This sets this machine's proxy. The Hub's own is set on the Hub.")).Style(s.Margin(6, 4, 0, 4))
	})
}

// custom is the custom proxy's address, the addresses that skip it and
// Save.
func (f *proxy) custom() {
	ui.Column().Style(s.Padding(10, 14), s.Gap(8)).Children(func() {
		labelled(nui.T("Address"), 36, func() { nui.PlainInput(f.url, "http://127.0.0.1:7890").Style(s.Font(nui.Mono)) })
		labelled(nui.T("No proxy for"), 36, func() { nui.PlainInput(f.noProxy, "*.corp.example, 10.0.0.0/8").Style(s.Font(nui.Mono)) })
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Show(func() bool {
				u, err := url.Parse(strings.TrimSpace(f.url.Get()))
				return err == nil && strings.HasPrefix(u.Scheme, "socks")
			}, func() {
				nui.Faint(nui.T("Claude Code does not support SOCKS proxies: use an http:// address if you use Claude.")).Style(s.Grow(1), s.MinWidth(0))
			})
			nui.Btn(nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).OnClick(f.save)
		})
	})
}

// labelled is a field with its label in it.
func labelled(label string, height float32, input func()) {
	kit.Field(ui.Row().Style(s.MinHeight(height), s.Padding(0, 12), s.Gap(8)), nui.RTile).Children(func() {
		ui.Text(label).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2), s.SingleLine(true), s.NoShrink(true))
		input()
	})
}

// save keeps the form; this machine's connections follow it from now.
func (f *proxy) save() {
	set := client.ProxySetting{Mode: f.mode.Peek(), URL: client.UnredactProxy(f.url.Peek(), f.saved), NoProxy: []string{f.noProxy.Peek()}}
	if set.Mode != client.ProxyCustom {
		set.URL = f.saved // kept for the next time Custom is chosen
	}
	if err := client.SaveProxy(set); err != nil {
		f.msg.Set(nui.T("Not saved: {0}", nui.ErrText(err)))
		return
	}
	f.saved = client.CurrentProxy().URL
	f.msg.Set("")
	f.url.Set(client.RedactProxy(f.saved))
	f.results.Set(nil)
	f.p.App.Reload(proxyKey)
}

// proxyStatus is what is in effect now, in a few words.
func proxyStatus(d nui.Data[client.ProxyStatus]) string {
	if !d.Ready {
		return ""
	}
	st := d.Value
	var out string
	switch {
	case st.Mode == client.ProxySystem && st.Proxy != "":
		out = nui.T("Following the system: using {0}", st.Proxy)
	case st.Mode == client.ProxySystem:
		out = nui.T("Following the system: no proxy")
	case st.Proxy != "":
		out = nui.T("Using {0}", st.Proxy)
	default:
		out = nui.T("No proxy")
	}
	if st.PAC {
		out += " · " + nui.T("PAC files are not supported")
	}
	return out
}

// test asks a neutral address and a vendor's API through the setting in
// effect.
func (f *proxy) test() {
	f.testing.Set(true)
	f.results.Set(nil)
	f.p.App.Background(func() {
		rs := client.ProbeProxy(context.Background())
		f.p.App.Update(func() {
			f.testing.Set(false)
			f.results.Set(rs)
		})
	})
}

func proxyResult(r client.ProxyResult) {
	host := r.URL
	if u, err := url.Parse(r.URL); err == nil {
		host = u.Host
	}
	k := nui.Tok()
	if r.OK() {
		ui.Text(nui.T("{0}: reachable · {1} ms", host, r.Took.Milliseconds())).Style(s.FontSize(nui.FSXs), s.TextColor(k.GreenFG))
		return
	}
	ui.Text(nui.T("{0}: {1}", host, nui.T(r.Why))).Style(s.FontSize(nui.FSXs), s.TextColor(k.RedFG))
}
