package settings

import (
	"context"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/netproxy"
)

// netForm is the Network section's own state: the proxy being edited.
type netForm struct {
	loaded  bool
	mode    string
	url     string // as shown: its password hidden
	saved   string // the saved address, with its password
	noProxy string
	msg     string
	testing bool
	results []netproxy.Result
}

const proxyKey = "settings:proxy"

// network is this machine's network proxy: every connection Paddock makes
// from here to the internet follows it (internal/netproxy), new ones at
// once; Paddock's own links (the Hub, local network, SSH) never use it.
// Desktop only: a phone's connections go its system's way.
func network(c *ui.Context, p *nui.Page, st *state) {
	pf := p.App.Platform()
	if pf.Phone || pf.Browser {
		return
	}
	f := &st.net
	if !f.loaded {
		s, err := netproxy.Load(netproxy.Home())
		f.loaded, f.mode, f.saved, f.url, f.noProxy = true, s.Mode, s.URL, netproxy.Redact(s.URL), strings.Join(s.NoProxy, ", ")
		if err != nil {
			f.msg = err.Error()
		}
	}
	d := nui.Load(p.App, proxyKey, func(context.Context, client.Source) (netproxy.Status, error) { return netproxy.Now(), nil })
	nui.GroupHead(c, nui.T("Network"))
	nui.CardList(c, func() {
		control := func() {
			mode := f.mode
			if nui.Seg(c, &mode, nui.Opts(netproxy.ModeSystem, nui.T("Follow the system"), netproxy.ModeOff, nui.T("None"),
				netproxy.ModeCustom, nui.T("Custom"))).Changed() {
				f.mode, f.msg = mode, ""
				if mode != netproxy.ModeCustom || f.saved != "" {
					saveProxy(p, f)
				}
			}
		}
		sub := proxyStatus(d)
		if width, _ := c.Size(); width < 640 {
			// The words over the choice, as Data's Source does in a narrow window.
			ui.Column(c).Children(func() {
				nui.SettingRow(c, nui.T("Network proxy"), sub, nil)
				ui.Row(c).Padding(0, 14, 10, 14).Children(control)
			})
		} else {
			nui.SettingRow(c, nui.T("Network proxy"), sub, control)
		}
		if f.mode == netproxy.ModeCustom {
			customProxy(c, p, f)
		}
		nui.SettingRow(c, nui.T("Test the connection"), "", func() {
			if nui.Btn(c, nui.T("Test"), "", nui.BtnDefault, nui.BtnSm).Disabled(f.testing).Clicked() {
				testProxy(p, f)
			}
		})
		if len(f.results) > 0 {
			ui.Column(c).Padding(8, 14, 10, 14).Gap(2).Children(func() {
				for _, r := range f.results {
					proxyResult(c, r)
				}
			})
		}
	})
	if f.msg != "" {
		nui.ErrorText(c, f.msg).Margin(8, 0, 0, 0)
	}
	if p.App.Settings().Source == "hub" {
		nui.Faint(c, nui.T("This sets this machine's proxy. The Hub's own is set on the Hub.")).Margin(6, 4, 0, 4)
	}
}

// customProxy is the custom proxy's address, the addresses that skip it
// and Save.
func customProxy(c *ui.Context, p *nui.Page, f *netForm) {
	k := nui.Tok(c)
	ui.Column(c).Padding(10, 14).Gap(8).Children(func() {
		field := func(label string, v *string, hint string) {
			ui.Row(c.Key(label)).MinHeight(36).Padding(0, 12).Gap(8).Radius(nui.RTile).Background(k.FieldBG).Border(1, k.FieldBorder).Children(func() {
				ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine()
				ui.TextInput(c, v).Placeholder(hint).Grow(1).MinWidth(0).FontSize(nui.FSSm).Font(nui.Mono).
					Background(ui.Color{}).Border(0, ui.Color{}).Padding(0)
			})
		}
		field(nui.T("Address"), &f.url, "http://127.0.0.1:7890")
		field(nui.T("No proxy for"), &f.noProxy, "*.corp.example, 10.0.0.0/8")
		ui.Row(c).Gap(8).Children(func() {
			if u, err := url.Parse(strings.TrimSpace(f.url)); err == nil && strings.HasPrefix(u.Scheme, "socks") {
				nui.Faint(c, nui.T("Claude Code does not support SOCKS proxies: use an http:// address if you use Claude.")).Grow(1).MinWidth(0)
			} else {
				ui.Spacer(c)
			}
			if nui.Btn(c, nui.T("Save"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
				saveProxy(p, f)
			}
		})
	})
}

// saveProxy keeps the form; this machine's connections follow it from now.
func saveProxy(p *nui.Page, f *netForm) {
	s := netproxy.Setting{Mode: f.mode, URL: netproxy.Unredact(f.url, f.saved), NoProxy: []string{f.noProxy}}
	if f.mode != netproxy.ModeCustom {
		s.URL = f.saved // kept for the next time Custom is chosen
	}
	if err := netproxy.Save(netproxy.Home(), s); err != nil {
		f.msg = nui.T("Not saved: {0}", err.Error())
		return
	}
	s = netproxy.Current()
	f.msg, f.saved, f.url, f.results = "", s.URL, netproxy.Redact(s.URL), nil
	p.App.Reload(proxyKey)
}

// proxyStatus is what is in effect now, in a few words.
func proxyStatus(d nui.Data[netproxy.Status]) string {
	if !d.Ready {
		return ""
	}
	s := d.Value
	var out string
	switch {
	case s.Mode == netproxy.ModeSystem && s.Proxy != "":
		out = nui.T("Following the system: using {0}", s.Proxy)
	case s.Mode == netproxy.ModeSystem:
		out = nui.T("Following the system: no proxy")
	case s.Proxy != "":
		out = nui.T("Using {0}", s.Proxy)
	default:
		out = nui.T("No proxy")
	}
	if s.PAC {
		out += " · " + nui.T("PAC files are not supported")
	}
	return out
}

// testProxy asks a neutral address and a vendor's API through the
// setting in effect.
func testProxy(p *nui.Page, f *netForm) {
	f.testing, f.results = true, nil
	go func() {
		var rs []netproxy.Result
		for _, t := range netproxy.Targets {
			rs = append(rs, netproxy.Probe(context.Background(), t))
		}
		p.App.Update(func() { f.testing, f.results = false, rs })
	}()
}

func proxyResult(c *ui.Context, r netproxy.Result) {
	host := r.URL
	if u, err := url.Parse(r.URL); err == nil {
		host = u.Host
	}
	k := nui.Tok(c)
	if r.OK() {
		ui.Text(c, nui.T("{0}: reachable · {1} ms", host, r.Took.Milliseconds())).FontSize(nui.FSXs).TextColor(k.GreenFG)
		return
	}
	ui.Text(c, nui.T("{0}: {1}", host, nui.T(r.Why))).FontSize(nui.FSXs).TextColor(k.RedFG)
}
