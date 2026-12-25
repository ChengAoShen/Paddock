package agents

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// installPoll is how often a running install is asked how it goes.
const installPoll = 1500 * time.Millisecond

// job is an install followed until it ends.
type job struct {
	running, ok bool
	log, err    string
}

// jobOf is the install of a program on a machine, kept for the app's run:
// it goes on while another page shows.
func jobOf(a *nui.App, id, dev string) *ui.Signal[*job] {
	return nui.StateOf(a, "agents.install:"+dev+"/"+id, func() *ui.Signal[*job] { return ui.NewSignal[*job](nil) })
}

// install installs program id on machine dev ("" the Hub, else a node's
// Device.ID, through the Hub) and follows it; done runs once it is there.
func install(a *nui.App, id, dev string, done func()) {
	at := jobOf(a, id, dev)
	tell := func(j job) { a.Update(func() { at.Set(&j) }) }
	at.Set(&job{running: true})
	src := a.Backend().Source()
	go func() {
		none := func() (*client.AgentInstall, error) { return nil, client.ErrUnsupported }
		start, status := none, none
		if in, ok := src.(client.LocalAgents); ok && dev == "" {
			start = func() (*client.AgentInstall, error) { return in.InstallAgent(context.Background(), id) }
			status = func() (*client.AgentInstall, error) { return in.AgentInstallStatus(context.Background(), id) }
		} else if in, ok := src.(client.NodeAPI); ok {
			start = func() (*client.AgentInstall, error) { return in.InstallAgentOn(context.Background(), dev, id) }
			status = func() (*client.AgentInstall, error) { return in.AgentInstallStatusOn(context.Background(), dev, id) }
		}
		r, err := start()
		if err != nil {
			tell(job{err: nui.ErrText(err)})
			return
		}
		for r != nil && r.Running {
			tell(job{running: true, log: r.Log})
			time.Sleep(installPoll)
			if next, err := status(); err == nil && next != nil {
				r = next
			}
		}
		if r == nil {
			r = &client.AgentInstall{}
		}
		tell(job{ok: r.OK, log: r.Log, err: r.Error})
		if r.OK {
			a.Update(func() {
				a.Refresh()
				done()
			})
		}
	}()
}

// act is the button of the program's version: on a phone the row's own.
func (d *panel) act(label, icon string) ui.Element {
	if d.p.Phone {
		return kit.PhoneBtn(label, nui.BtnPrimary).Style(s.Grow(0), s.Basis(s.Auto), s.Padding(0, 18), s.NoShrink(true))
	}
	return nui.Btn(label, icon, nui.BtnDefault, nui.BtnSm)
}

// installButton installs an agent program with one click and follows it
// until it is done. Newly installed on the Hub, where the pool is, it is
// set up next (Claude Code and Codex need no setting up).
func (d *panel) installButton(update bool) {
	k, p, pr := nui.Tok(), d.p, d.pr
	at := jobOf(p.App, pr.ID, d.at.on())
	start := func() {
		install(p.App, pr.ID, d.at.on(), func() {
			if d.at.here && !update && !client.RoutesByModel(pr.ID) && p.Router.Path() == "/agents" {
				openSetup(p.Page, pr, nil)
			}
		})
	}
	locked := func() bool { return !p.full() }
	tail := func() string {
		j := at.Get()
		if j == nil {
			return ""
		}
		lines := strings.Split(strings.TrimSpace(j.log), "\n")
		if t := strings.Join(lines[max(0, len(lines)-6):], "\n"); t != "" || j.running {
			return t
		}
		return j.err
	}
	ui.DynamicOn(func() string {
		switch j := at.Get(); {
		case j != nil && j.running:
			return "running"
		case j != nil && (!j.ok || j.err != ""):
			return "failed"
		}
		return ""
	}, func(how string) {
		switch how {
		case "running":
			ui.Row().Style(s.Gap(4)).Tooltip(tail).Children(func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Text(nui.T("Installing…")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3))
			})
		case "failed":
			ui.Text(nui.T("Install failed")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Red)).Tooltip(tail)
			d.act(nui.T("Retry"), "").Disabled(locked).OnClick(start)
		default:
			label := nui.T("Install")
			if update {
				label = nui.T("Update")
			}
			d.act(label, "download").Disabled(locked).Tooltip(pr.Install).OnClick(start)
		}
	})
}
