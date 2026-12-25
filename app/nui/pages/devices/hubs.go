package devices

import (
	"context"
	"net"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// pairWith is the pairing the phone's Me tab uses (nui.Pairing), asked
// for by its methods alone.
type pairWith interface {
	PairWith(offer string) (string, error)
}

const hubsKey = "devices:hubs"

// hubsSection lists the Hubs this device paired with, and joins another.
func hubsSection(p *nui.Page, hl nui.HubLinks) {
	k := nui.Tok()
	hubs := nui.Load(p, hubsKey, func(context.Context, client.Source) ([]nui.HubSummary, error) { return hl.Hubs() })
	err := ui.NewSignal("")
	do := func(fn func() error) {
		run(p, fn, func(e error) {
			if e != nil {
				err.Set(nui.ErrText(e))
			}
			p.App.Reload(hubsKey)
		})
	}
	section(func() {
		sectHead(nui.T("Hubs this device can reach"))
		nui.CardList(func() {
			ui.For(hubs.Value, func(h nui.HubSummary) string { return h.ID }, func(h nui.HubSummary) {
				ui.Row().Style(s.MinHeight(46), s.Padding(0, 12), s.Gap(10)).Children(func() {
					nui.Icon("link", 15).Style(s.TextColor(k.Text2))
					ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(h.Name).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
						ago := p.AgoText(h.PairedAt)
						nui.Faint(func() string {
							line := nui.PermName(h.Perm) + " · " + nui.T("paired {0}", ago())
							if h.Route != "" {
								line += " · " + nui.LinkName(h.Route)
							}
							if w := p.Workspace(); p.Phone && h.Current && w != nil && w.Source == "hub" {
								if w.Hub.Encrypted {
									line += " · " + nui.T("end-to-end encrypted")
								}
								if w.Hub.RelayLimit {
									line += " · " + nui.RelayBusy()
								}
							}
							return line
						}).Style(s.SingleLine(true))
					})
					if h.Current {
						nui.Chip("", nui.T("In use"))
					} else {
						nui.Btn(nui.T("Use"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { do(func() error { return hl.UseHub(h.ID) }) })
					}
					nui.Btn(nui.T("Forget"), "", nui.BtnGhost, nui.BtnSm).OnClick(func() {
						confirm(p, nui.T("Forget"), nui.T("Forget {0}?", h.Name), nui.T("Forget"), func() { do(func() error { return hl.ForgetHub(h.ID) }) })
					})
				})
			})
			if p.Phone {
				nui.PairRows(p)
				return
			}
			ui.Row().Style(s.MinHeight(52), s.Padding(0, 12), s.Gap(10)).Children(func() { joinRow(p, err) })
		})
		errUnder(err)
	})
}

// joinRow joins a Hub by its pasted link.
func joinRow(p *nui.Page, err *ui.Signal[string]) {
	pw, canJoin := p.App.Backend().(pairWith)
	code, joining := ui.NewSignal(""), ui.NewSignal(false)
	nui.PairLinkRow(code, nui.T("Join"), func() bool { return joining.Get() || !canJoin }, false, func() {
		link, why := nui.PairLink(code.Peek())
		if why != "" {
			err.Set(why)
			return
		}
		joining.Set(true)
		err.Set("")
		nui.PairWithLink(p.App, pw.PairWith, link, func(e error) {
			joining.Set(false)
			if e != nil {
				err.Set(nui.ErrText(e))
				return
			}
			code.Set("")
			p.App.Reload(hubsKey)
		})
	}).Style(s.Grow(1))
}

// forwardsSection lists the ports forwarded to this computer (a localhost
// link of a conversation that runs on the Hub or a node, opened through
// the Hub), each with a button that closes it. Nothing shows while there
// are none.
func forwardsSection(p *nui.Page, pf nui.PortForwards) {
	k := nui.Tok()
	list := nui.PickList(p, func(*client.Workspace) []nui.PortForward { return pf.PortForwards() })
	hub := nui.Pick(p, func(w *client.Workspace) string { return w.Hub.Name })
	ui.Show(func() bool { return len(list.Get()) > 0 }, func() {
		section(func() {
			sectHead(nui.T("Forwarded ports"))
			nui.CardList(func() {
				ui.For(list, func(f nui.PortForward) int { return f.Local }, func(f nui.PortForward) {
					local := "127.0.0.1:" + strconv.Itoa(f.Local)
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.MinHeight(46), s.Padding(0, 12)).Children(func() {
						nui.Icon("link", 14).Style(s.TextColor(k.Text2))
						ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(net.JoinHostPort(f.Host, strconv.Itoa(f.Port))).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
								ui.Text(func() string {
									if f.Node != "" {
										return nui.T("on {0}", f.Node)
									}
									return nui.T("on {0}", hub.Get())
								}).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.SingleLine(true))
							})
							sub := nui.T("Opens here as {0}", local)
							if f.Conns > 0 {
								sub += " · " + nui.T("{0} open", f.Conns)
							}
							nui.Faint(sub).Style(s.SingleLine(true))
							if f.Error != "" {
								ui.Text(f.Error).Style(s.FontSize(nui.FSXs), s.TextColor(k.Red))
							}
						})
						c := ui.Current()
						nui.Btn(nui.T("Open"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { c.OpenURL("http://" + local + "/") })
						nui.Btn(nui.T("Close port"), "", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Stop forwarding this port")).OnClick(func() {
							toastAnd(p)(pf.ClosePortForward(f.Local))
						})
					})
				})
			})
		})
	})
}
