package session

import (
	"net"
	"net/url"
	"strconv"
	"strings"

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

// forwardAsk is the question a localhost link asks.
type forwardAsk struct {
	open bool
	url  string
	at   elsewhere
	host string
	port int
	busy bool
	err  string
}

// followLink follows a link of the agent's text: a localhost link of a
// conversation that runs elsewhere asks first.
func followLink(p *nui.Page, st *state, svc ui.Services, link string) {
	if host, port, ok := localTarget(link); ok && st.runs.ok {
		st.forward = &forwardAsk{open: true, url: link, at: st.runs, host: host, port: port}
		return
	}
	if _, _, ok := localTarget(link); ok && st.runs.needFull {
		p.App.ToastAction(nui.T("This address is on {0}. Opening it from here needs full permission on the Hub.", st.runs.machine),
			nui.T("Open here anyway"), func() { openLink(p, svc, link) })
		return
	}
	if to, ok := pagePath(link); ok {
		p.Go(to)
		return
	}
	if d, ok := linkedDeliverable(p.Workspace(), st.dir, link); ok { // a deliverable the message names
		if d.Kind == "image" {
			st.openImage("dlv:" + d.ID)
		} else {
			p.Go("/deliverables/" + d.ID)
		}
		return
	}
	if fp := linkedFile(st.dir, link); fp != "" {
		openFile(p, svc, fp, st.filesHere)
		return
	}
	openLink(p, svc, link)
}

// openThroughHub makes (or finds) the forward and opens the link through
// it.
func openThroughHub(p *nui.Page, st *state, svc ui.Services) {
	fa := st.forward
	pf, ok := p.App.Backend().(nui.PortForwards)
	if !ok || fa == nil {
		return
	}
	fa.busy, fa.err = true, ""
	run := func() {
		f, err := pf.ForwardPort(fa.at.node, fa.host, fa.port)
		p.App.Update(func() {
			fa.busy = false
			if err != nil {
				fa.err = nui.ErrText(err)
				return
			}
			fa.open = false
			if st.forward == fa {
				st.forward = nil
			}
			svc.OpenURL(throughForward(fa.url, f.Local))
		})
	}
	if nui.SyncReads {
		run()
		return
	}
	go run()
}

func forwardDialog(c *ui.Context, p *nui.Page, st *state) {
	fa := st.forward
	if fa == nil {
		return
	}
	if !fa.open {
		st.forward = nil
		return
	}
	k := nui.Tok(c)
	svc := c.Services()
	addr := net.JoinHostPort(fa.host, strconv.Itoa(fa.port))
	nui.Modal(c, &fa.open, nui.T("This address is on {0}", fa.at.machine), 480, func() {
		ui.Text(c, nui.T("{0} is a port on {1}, where this conversation runs. This machine cannot reach it directly.", addr, fa.at.machine)).TextColor(k.Text)
		ui.Text(c, nui.T("Opened through the Hub, it stays forwarded here until you close it in Devices or quit Paddock.")).FontSize(nui.FSSm).TextColor(k.Text2)
		if fa.err != "" {
			nui.ErrorText(c, fa.err)
		}
	}, func() {
		if nui.Btn(c, nui.T("Open here anyway"), "", nui.BtnGhost, nui.BtnSm).Disabled(fa.busy).Clicked() && !fa.busy {
			link := fa.url
			fa.open = false
			openLink(p, svc, link)
		}
		ui.Row(c).Grow(1)
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			fa.open = false
		}
		if fa.busy {
			ui.Spinner(c).Size(14, 14)
		}
		if nui.Btn(c, nui.T("Open through the Hub"), "", nui.BtnPrimary, nui.BtnSm).Disabled(fa.busy).Clicked() && !fa.busy {
			openThroughHub(p, st, svc)
		}
	})
}
