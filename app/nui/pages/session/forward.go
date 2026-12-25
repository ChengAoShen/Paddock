package session

import (
	"context"
	"net"
	"net/url"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Links to localhost in a conversation that runs on another machine
// (http://localhost:3000 of a dev server the agent started on the Hub, or
// on a node): the browser of this computer cannot reach them. Clicking
// one offers to open it through the Hub: Paddock forwards the port to
// this computer's loopback (nui.PortForwards) and opens that instead.
// Conversations on this machine, and phones, are untouched.

// elsewhere is the machine a conversation runs on, when it is not this
// computer and its ports can be forwarded here.
type elsewhere struct {
	ok      bool
	node    string // the Hub's name of the node; "" is the Hub's own machine
	machine string // the machine's name as shown
	// needFull: the conversation runs on another machine, and this
	// device may not have the Hub forward a port (less than full
	// permission): a localhost link says so instead of opening dead.
	needFull bool
}

func whereRuns(p *nui.Page, w *client.Workspace, ag client.Agent) elsewhere {
	if p.Phone || w == nil {
		return elsewhere{}
	}
	if _, ok := p.App.Backend().(nui.PortForwards); !ok {
		return elsewhere{}
	}
	machine := ag.Device
	if machine == "" {
		machine = w.Hub.Name
	}
	if nui.IsHere(w, machine) {
		return elsewhere{} // this computer: its own loopback
	}
	// The Hub forwards ports for devices with full permission only.
	if !nui.Can(w, "full") {
		return elsewhere{needFull: true, machine: nui.MachineName(machine)}
	}
	onHub := ag.Device == "" || ag.Device == w.Hub.Name
	for _, d := range w.Devices {
		if d.Kind == "hub" && d.Name == ag.Device {
			onHub = true
		}
	}
	switch {
	case onHub && w.Source == "hub":
		// The Hub is another machine than this desktop.
		return elsewhere{ok: true, machine: w.Hub.Name}
	case onHub:
		return elsewhere{}
	}
	// A node of the Hub: its name there, which the session's device may
	// show under another (a label).
	node := ag.Device
	for _, d := range w.Devices {
		if d.Name == ag.Device && strings.HasPrefix(d.ID, "node:") {
			node = strings.TrimPrefix(d.ID, "node:")
		}
	}
	return elsewhere{ok: true, node: node, machine: ag.Device}
}

// localTarget is the loopback host and port a link points at: http or
// https to localhost, 127.0.0.1 or [::1].
func localTarget(raw string) (host string, port int, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", 0, false
	}
	host = strings.ToLower(u.Hostname())
	switch host {
	case "localhost", "127.0.0.1", "::1":
	default:
		return "", 0, false
	}
	port = 80
	if u.Scheme == "https" {
		port = 443
	}
	if s := u.Port(); s != "" {
		if port, err = strconv.Atoi(s); err != nil {
			return "", 0, false
		}
	}
	return host, port, true
}

// throughForward is the link with the forward's local port in place of
// the machine's own.
func throughForward(raw string, local int) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Host = net.JoinHostPort("127.0.0.1", strconv.Itoa(local))
	return u.String()
}

// askForward asks how to open link, a port of the machine the conversation
// runs on: through the Hub, which forwards the port to this computer.
func (cv *convo) askForward(c *ui.Context, link string, at elsewhere, host string, port int) {
	act := nui.NewAction(cv.app)
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	cv.app.OpenDialog(func(open *ui.Signal[bool]) {
		k := nui.Tok()
		nui.Modal(open, nui.T("This address is on {0}", at.machine), 480, func(func()) {
			ui.Text(nui.T("{0} is a port on {1}, where this conversation runs. This machine cannot reach it directly.", addr, at.machine)).Style(s.TextColor(k.Text))
			ui.Text(nui.T("Opened through the Hub, it stays forwarded here until you close it in Devices or quit Paddock.")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			act.ErrorLine()
		}, func(done func()) {
			nui.Btn(nui.T("Open here anyway"), "", nui.BtnGhost, nui.BtnMd).Disabled(act.Busy).OnClick(func() {
				done()
				openURL(c, link)
			})
			ui.Spacer()
			ui.Show(act.Busy, func() { ui.Spinner().Style(s.Width(14), s.Height(14)) })
			nui.DialogFoot(nui.T("Open through the Hub"), nui.BtnPrimary, act.Busy.Get, func() {
				var f nui.PortForward
				act.Run(func(context.Context, client.Source) error {
					pf, ok := cv.app.Backend().(nui.PortForwards)
					if !ok {
						return client.ErrUnsupported
					}
					var err error
					f, err = pf.ForwardPort(at.node, host, port)
					return err
				}, func() {
					open.Set(false)
					c.OpenURL(throughForward(link, f.Local))
				})
			})(done)
		})
	})
}
