package devices

import (
	"context"
	"maps"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ── Set as Hub ──────────────────────────────────────────────

// makeHub is the sheet that makes a computer reached over SSH the Hub
// (desktop): this Hub puts Paddock there, starts the Hub's services and
// gets a pairing link from it (client.NodeAPI), this computer pairs with
// it (nui.HubJoiner), and Switch to it now changes the source, this
// computer then running agents for it. Nothing is switched before the
// pairing succeeded, and nothing moves.
type makeHub struct {
	p             *nui.Page
	open          *ui.Signal[bool]
	host          string
	access        access
	started, busy *ui.Signal[bool]
	steps         *ui.Signal[map[string]client.HubStep] // upload, start, pair, join
	restarts      *ui.Signal[bool]                      // its services do not start by themselves after a restart
	id, name      *ui.Signal[string]                    // the Hub, once paired
	err           *ui.Signal[string]
}

// hubSteps are the sheet's steps, in order.
var hubSteps = []string{"upload", "start", "pair", "join"}

// canMakeHub: the data source sets computers up as Hubs and this computer
// pairs with one without switching (the desktop app).
func canMakeHub(p *nui.Page) bool {
	if p.Phone || !inShell(p) {
		return false
	}
	_, joins := p.App.Backend().(nui.HubJoiner)
	_, makes := p.App.Backend().Source().(client.NodeAPI)
	return joins && makes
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
	return nui.T("Pair this machine with it")
}

func (h *makeHub) step(st client.HubStep) {
	m := maps.Clone(h.steps.Peek())
	m[st.Step] = st
	h.steps.Set(m)
}

// start runs the steps. A sheet closed meanwhile no longer shows them.
func (h *makeHub) start() {
	if h.busy.Peek() {
		return
	}
	p := h.p
	h.started.Set(true)
	h.busy.Set(true)
	h.err.Set("")
	h.steps.Set(map[string]client.HubStep{})
	name := ""
	if w := p.Workspace(); w != nil {
		name = w.Hub.Name
	}
	key, password := h.access.key.Peek(), h.access.password.Peek()
	src := p.App.Backend().Source()
	joiner, _ := p.App.Backend().(nui.HubJoiner)
	var made *client.HubMade
	run(p, func() (err error) {
		maker, ok := src.(client.NodeAPI)
		if !ok || joiner == nil {
			return client.ErrUnsupported
		}
		made, err = maker.MakeHub(context.Background(), h.host, key, password, name, func(st client.HubStep) {
			p.App.Update(func() { h.step(st) })
		})
		return err
	}, func(err error) {
		if err != nil {
			h.busy.Set(false)
			if h.access.asked(h.host, err) {
				h.started.Set(false)
			} else {
				h.err.Set(nui.ErrText(err))
			}
			return
		}
		h.restarts.Set(!made.Persistent)
		h.step(client.HubStep{Step: "join", State: "running"})
		var id, hub string
		run(p, func() (err error) { id, hub, err = joiner.JoinHub(made.Link); return err }, func(err error) {
			h.busy.Set(false)
			if err != nil {
				h.step(client.HubStep{Step: "join", State: "failed", Error: nui.ErrText(err)})
				return
			}
			h.step(client.HubStep{Step: "join", State: "done"})
			h.name.Set(hub)
			h.id.Set(id)
		})
	})
}

// openMakeHub opens the sheet for host.
func openMakeHub(p *nui.Page, host string) {
	host = strings.TrimSpace(host)
	p.OpenDialog(func(open *ui.Signal[bool]) {
		h := &makeHub{p: p, open: open, host: host, access: newAccess(), started: ui.NewSignal(false), busy: ui.NewSignal(false),
			steps: ui.NewSignalFunc(map[string]client.HubStep{}, nil), restarts: ui.NewSignal(false), id: ui.NewSignal(""), name: ui.NewSignal(""), err: ui.NewSignal("")}
		asks := func() string { // the key or the password, before the steps
			if h.started.Get() {
				return ""
			}
			return h.access.step()
		}
		nui.Modal(open, nui.T("Set {0} as the Hub", host), 500, func(func()) {
			ui.Column().Style(s.Gap(12)).Children(func() {
				ui.DynamicOn(asks, func(step string) {
					switch step {
					case "trust":
						h.access.trustView()
					case "password":
						h.access.passwordView(host, h.start)
					default:
						h.view()
					}
				})
			})
		}, func(done func()) { h.foot(asks, done) },
			nui.Busy(func() bool { return h.busy.Get() || h.started.Get() || h.access.password.Get() != "" }))
	})
}

func (h *makeHub) view() {
	// the warning stays; what it does folds away
	say(nui.T("What is on the current Hub stays there."))
	ui.Show(h.started, func() {
		nui.CardList(func() {
			for _, step := range hubSteps {
				ui.DynamicOn(func() client.HubStep { return h.steps.Get()[step] }, func(st client.HubStep) { hubStepRow(hubStepLabel(step, h.host), st) })
			}
		})
	})
	ui.Show(h.restarts, func() {
		nui.Faint(nui.T("Its services run until {0} restarts. After that, run {1} there again.", h.host, "paddock hub start"))
	})
	ui.Show(func() bool { return h.err.Get() != "" && !h.failed() }, func() { nui.ErrorText(h.err) })
	ui.Show(func() bool { return h.id.Get() != "" }, func() {
		ui.Text(func() string {
			return nui.T("This machine is paired with {0}. Nothing has switched yet.", h.name.Get())
		}).
			Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(nui.Tok().Text))
	})
	kit.HowItWorks(nui.T("{0} becomes the Hub, where new agents, conversations and subscriptions live. This machine runs agents for it too.", h.host),
		nui.T("To switch back: Settings › About › Source › This machine."))
}

// failed: a step says itself what went wrong.
func (h *makeHub) failed() bool {
	for _, st := range h.steps.Get() {
		if st.State == "failed" {
			return true
		}
	}
	return false
}

func (h *makeHub) foot(asks func() string, done func()) {
	paired := func() bool { return h.id.Get() != "" }
	nui.Btn(func() string {
		switch {
		case paired():
			return nui.T("Later")
		case h.busy.Get():
			return nui.T("Close")
		}
		return nui.T("Cancel")
	}, "", nui.BtnDefault, nui.BtnMd).OnClick(done)
	nui.Btn(func() string {
		switch {
		case paired():
			return nui.T("Switch to it now")
		case h.busy.Get():
			return nui.T("Setting up…")
		case h.started.Get():
			return nui.T("Try again")
		case asks() == "password":
			return nui.T("Continue")
		case asks() == "trust":
			return nui.T("Trust and continue")
		}
		return nui.T("Set it up")
	}, "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool {
		return h.busy.Get() || h.host == "" || asks() == "password" && h.access.password.Get() == ""
	}).OnClick(func() {
		if !paired() {
			h.start()
			return
		}
		done()
		// The source becomes the Hub just paired with, this computer
		// running agents for it.
		id := h.id.Peek()
		run(h.p, func() error { return h.p.App.Backend().(nui.HubJoiner).SwitchToHub(id, true) }, toastAnd(h.p))
	})
}

// hubStepRow is one step: what it does, how it goes, and its error.
func hubStepRow(label string, st client.HubStep) {
	ui.Column().Style(s.Padding(8, 12), s.Gap(4)).Children(func() {
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.Text(label).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.Grow(1), s.MinWidth(0))
			switch st.State {
			case "":
				nui.Status(client.StatusQueued, nui.T("Waiting"))
			case "running":
				nui.Status(client.StatusRunning, nui.T("Working"))
			case "done":
				nui.Status(client.StatusDone, nui.T("Done"))
			default:
				nui.Status(client.StatusError, nui.T("Failed"))
			}
		})
		if st.State == "running" && st.Detail != "" {
			nui.Faint(st.Detail)
		}
		if st.State == "failed" && st.Error != "" {
			nui.ErrorText(st.Error)
		}
	})
}
