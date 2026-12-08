package devices

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Make this the Hub ───────────────────────────────────────

// hubState is the sheet that makes a computer reached over SSH the Hub
// (desktop): this Hub puts Paddock there, starts the Hub's services and
// gets a pairing link from it (client.HubMaker), this computer pairs with
// it (nui.HubJoiner), and Switch to it now changes the source, this
// computer then running agents for it. Nothing is switched before the
// pairing succeeded, and nothing moves.
type hubState struct {
	open, started, busy bool
	host                string
	// an unknown host key, or a host that refused every key, as when
	// adding a computer
	trustHost, fingerprint string
	needPassword, refused  bool
	password               string

	steps map[string]client.HubStep // upload, start, pair, join
	made  *client.HubMade
	hubID string
	hubTo string // the Hub's name, once paired
	err   string
	run   int // the run of the steps the sheet shows: a closed sheet's are dropped
}

// hubSteps are the sheet's steps, in order.
var hubSteps = []string{"upload", "start", "pair", "join"}

var hubRuns int

// canMakeHub: the data source sets computers up as Hubs and this computer
// pairs with one without switching (the desktop app).
func canMakeHub(p *nui.Page) bool {
	if p.Phone || p.App.Platform().Browser {
		return false
	}
	_, joins := p.App.Backend().(nui.HubJoiner)
	_, makes := p.App.Backend().Source().(client.HubMaker)
	return joins && makes
}

// openMakeHub opens the sheet for host.
func openMakeHub(st *state, host string) {
	st.hub = hubState{open: true, host: strings.TrimSpace(host), steps: map[string]client.HubStep{}}
}

func hubStepLabel(step, host string) string {
	switch step {
	case "upload":
		return nui.T("Put Paddock on {0}", host)
	case "start":
		return nui.T("Start the Hub's services there")
	case "pair":
		return nui.T("Get a pairing code from it")
	}
	return nui.T("Pair this computer with it")
}

// startMakeHub runs the steps; fp is the host key the user trusted.
func startMakeHub(p *nui.Page, st *state, fp string) {
	h := &st.hub
	hubRuns++
	run := hubRuns
	h.started, h.busy, h.err, h.run = true, true, "", run
	h.steps = map[string]client.HubStep{}
	host, password := h.host, h.password
	name := ""
	if w := p.Workspace(); w != nil {
		name = w.Hub.Name
	}
	src := p.App.Backend().Source()
	joiner, _ := p.App.Backend().(nui.HubJoiner)
	// update applies f while the sheet still shows this run.
	update := func(f func()) {
		p.App.Update(func() {
			if h.open && h.run == run {
				f()
			}
		})
	}
	work := func() {
		maker, ok := src.(client.HubMaker)
		if !ok || joiner == nil {
			update(func() { h.busy, h.err = false, nui.ErrText(client.ErrUnsupported) })
			return
		}
		made, err := maker.MakeHub(context.Background(), host, fp, password, name, func(s client.HubStep) {
			update(func() { h.steps[s.Step] = s })
		})
		var pe *client.PasswordError
		var uh *client.UnknownHostError
		switch {
		case errors.As(err, &pe):
			update(func() {
				h.busy, h.started = false, false
				h.needPassword, h.refused, h.password = true, pe.Refused, ""
			})
			return
		case errors.As(err, &uh):
			update(func() {
				h.busy, h.started = false, false
				h.trustHost, h.fingerprint = uh.Host, uh.Fingerprint
				if h.trustHost == "" {
					h.trustHost = host
				}
			})
			return
		case err != nil:
			update(func() { h.busy, h.err = false, nui.ErrText(err) })
			return
		}
		update(func() {
			h.made = made
			h.steps["join"] = client.HubStep{Step: "join", State: "running"}
		})
		id, hubName, err := joiner.JoinHub(made.Link)
		update(func() {
			h.busy = false
			if err != nil {
				h.steps["join"] = client.HubStep{Step: "join", State: "failed", Error: nui.ErrText(err)}
				return
			}
			h.steps["join"] = client.HubStep{Step: "join", State: "done"}
			h.hubID, h.hubTo = id, hubName
		})
	}
	if nui.SyncReads {
		work()
		return
	}
	go work()
}

// switchToHub switches the source to the Hub the sheet paired with, this
// computer running agents for it.
func switchToHub(p *nui.Page, id string) {
	hj, ok := p.App.Backend().(nui.HubJoiner)
	if !ok {
		return
	}
	work := func() {
		err := hj.SwitchToHub(id, true)
		p.App.Update(func() {
			if err != nil {
				p.App.Toast(nui.ErrText(err))
			}
			p.App.Refresh()
		})
	}
	if nui.SyncReads {
		work()
		return
	}
	go work()
}

// makeHubDialog is the sheet (st.hub.open).
func makeHubDialog(c *ui.Context, p *nui.Page, st *state) {
	h := &st.hub
	if !h.open {
		return
	}
	k := nui.Tok(c)
	open := true
	host := h.host
	nui.SheetDialog(c, &open, nui.T("Make {0} the Hub", host), 500, func() {
		ui.Column(c).Gap(12).Children(func() {
			switch {
			case !h.started && h.fingerprint != "" && !h.needPassword:
				ui.Text(c, nui.T("First time connecting to {0}. To be sure it is really that computer, compare this fingerprint with the one the host shows:", h.trustHost)).
					FontSize(nui.FSSm).TextColor(k.Text)
				ui.Text(c, h.fingerprint).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Padding(8).Radius(6).Background(k.Well).Selectable()
				nui.Faint(c, nui.T("To see it, run on the host: {0}", "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"))
				return
			case !h.started && h.needPassword:
				ui.Text(c, nui.T("{0} did not accept any of your SSH keys. Enter its login password once: Paddock uses it only to install its own key there, and does not save it.", host)).
					FontSize(nui.FSSm).TextColor(k.Text)
				if nui.TextBox(c, &h.password, "").Password().AutoFocus().Submitted() && h.password != "" && !h.busy {
					startMakeHub(p, st, h.fingerprint)
				}
				if h.refused {
					nui.ErrorText(c, nui.T("Wrong password, try again."))
				}
				return
			}
			ui.Text(c, nui.T("{0} becomes the Hub: new agents, conversations and subscriptions live there. This computer becomes one of its computers and runs agents for it too (you can turn that off).", host)).
				FontSize(nui.FSSm).TextColor(k.Text)
			ui.Text(c, nui.T("Conversations and subscriptions already on the current Hub stay there and are not moved.")).FontSize(nui.FSSm).TextColor(k.Text2)
			if h.started {
				nui.CardList(c, func() {
					for _, s := range hubSteps {
						hubStepRow(c.Key(s), h, s, host)
					}
				})
			}
			if h.made != nil && !h.made.Persistent {
				nui.Faint(c, nui.T("Its services run until {0} restarts; after a restart, run {1} and {2} there again.", host, "paddock agentd --detach", "paddock hub"))
			}
			if h.err != "" && !anyFailed(h) {
				nui.ErrorText(c, h.err)
			}
			if h.hubID != "" {
				ui.Text(c, nui.T("This computer is paired with {0}. Nothing has switched yet.", h.hubTo)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
			}
			nui.Faint(c, nui.T("To switch back: Settings › Data › Source › This computer."))
		})
	}, func() {
		switch {
		case h.hubID != "":
			if nui.Btn(c, nui.T("Later"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				open = false
			}
			if nui.Btn(c, nui.T("Switch to it now"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
				id := h.hubID
				open = false
				switchToHub(p, id)
			}
		case h.busy:
			if nui.Btn(c, nui.T("Close"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				open = false
			}
			nui.Btn(c, nui.T("Setting up…"), "", nui.BtnPrimary, nui.BtnMd).Disabled(true)
		default:
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				open = false
			}
			label := nui.T("Set it up")
			switch {
			case h.started:
				label = nui.T("Try again")
			case h.needPassword:
				label = nui.T("Continue")
			case h.fingerprint != "":
				label = nui.T("Trust and continue")
			}
			ok := host != "" && (!h.needPassword || h.password != "")
			if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
				startMakeHub(p, st, h.fingerprint)
			}
		}
	})
	if !open {
		st.hub = hubState{}
	}
}

func anyFailed(h *hubState) bool {
	for _, s := range h.steps {
		if s.State == "failed" {
			return true
		}
	}
	return false
}

// hubStepRow is one step: what it does, how it goes, and its error.
func hubStepRow(c *ui.Context, h *hubState, step, host string) {
	k := nui.Tok(c)
	s, seen := h.steps[step]
	ui.Column(c).Padding(8, 12).Gap(4).Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			ui.Text(c, hubStepLabel(step, host)).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0)
			switch {
			case !seen:
				nui.Status(c, client.StatusQueued, nui.T("Waiting"))
			case s.State == "running":
				nui.Status(c, client.StatusRunning, nui.T("Working"))
			case s.State == "done":
				nui.Status(c, client.StatusDone, nui.T("Done"))
			default:
				nui.Status(c, client.StatusError, nui.T("Failed"))
			}
		})
		if seen && s.State == "running" && s.Detail != "" {
			nui.Faint(c, s.Detail)
		}
		if seen && s.State == "failed" && s.Error != "" {
			nui.ErrorText(c, s.Error)
		}
	})
}
