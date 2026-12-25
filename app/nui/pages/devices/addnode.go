package devices

import (
	"context"
	"errors"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ── Adding a machine ────────────────────────────────────────

// access is how the Hub gets into a host over SSH: the host key the person
// trusts, or a password given once to install the Hub's own key there,
// never stored. Adding a machine and Set as Hub ask for it alike.
type access struct {
	trust, key *ui.Signal[string] // an unknown host, and the fingerprint it shows
	needs      *ui.Signal[bool]   // the host refused every key
	refused    *ui.Signal[bool]   // and the password
	password   *ui.Signal[string]
}

func newAccess() access {
	return access{trust: ui.NewSignal(""), key: ui.NewSignal(""), needs: ui.NewSignal(false), refused: ui.NewSignal(false), password: ui.NewSignal("")}
}

// asked takes an error that asks for the key or the password of host.
func (x access) asked(host string, err error) bool {
	var pe *client.PasswordError
	var uh *client.UnknownHostError
	switch {
	case errors.As(err, &pe):
		x.needs.Set(true)
		x.refused.Set(pe.Refused)
		x.password.Set("")
	case errors.As(err, &uh):
		if uh.Host != "" {
			host = uh.Host
		}
		x.trust.Set(host)
		x.key.Set(uh.Fingerprint)
	default:
		return false
	}
	return true
}

// step is what it asks for now: "password", "trust" or "" (nothing).
func (x access) step() string {
	switch {
	case x.needs.Get():
		return "password"
	case x.key.Get() != "":
		return "trust"
	}
	return ""
}

func say(text string) {
	ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text))
}

// trustView asks whether the host key is the host's.
func (x access) trustView() {
	say(nui.T("First time connecting to {0}. Check that the host shows this fingerprint:", x.trust.Peek()))
	kit.Well(ui.Text(x.key).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.Padding(8)), 6).Selectable()
	kit.HowItWorks(nui.T("To see it, run on the host: {0}", "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"))
}

// passwordView asks for host's password; Enter runs submit.
func (x access) passwordView(host string, submit func()) {
	say(nui.T("{0} did not accept your SSH keys. Enter its password once to install a key. It is not saved.", host))
	field(nui.T("Password"), func() {
		nui.TextBox(x.password, "").Password(true).OnSubmit(func() {
			if x.password.Peek() != "" {
				submit()
			}
		}).AutoFocus()
	})
	ui.Show(x.refused, func() { nui.ErrorText(nui.T("Wrong password, try again.")) })
}

func field(label string, input func()) {
	ui.Column().Style(s.Gap(4)).Children(func() {
		nui.SectLabel(label)
		input()
	})
}

// openAdd opens the form that adds a machine: over SSH, or ("invite") the
// command with a code for one this computer cannot reach.
func openAdd(p *nui.Page, how string) {
	p.OpenDialog(func(open *ui.Signal[bool]) {
		ui.Watch(open.Get, func(on, _ bool) {
			if !on && p.Query("add") == how && how != "" {
				p.Replace("/devices")
			}
		})
		if how == "invite" {
			inviteDialog(p, open)
		} else {
			sshDialog(p, open)
		}
	})
}

// sshForm adds a machine over SSH: a host the Hub puts agentd on.
type sshForm struct {
	p          *nui.Page
	open       *ui.Signal[bool]
	host, name *ui.Signal[string]
	access     access
	// hosts: the Hub's ssh config, offered to pick from; picked is the one
	// chosen (its alias is what connects, keeping its config).
	hosts  *ui.Signal[[]client.SSHHost]
	picked *ui.Signal[client.SSHHost]
	busy   *ui.Signal[bool]
	err    *ui.Signal[string]
}

// target is the host as it connects: a config entry by its alias, which
// has its keys, port and jumps.
func (f *sshForm) target() string {
	host := strings.TrimSpace(f.host.Get())
	if h := f.picked.Get(); h.Alias != "" && host == sshTarget(h) {
		return h.Alias
	}
	return host
}

func (f *sshForm) add() {
	if f.busy.Peek() || f.target() == "" {
		return
	}
	f.busy.Set(true)
	f.err.Set("")
	host, name, key, password := f.target(), strings.TrimSpace(f.name.Peek()), f.access.key.Peek(), f.access.password.Peek()
	src := f.p.App.Backend().Source()
	run(f.p, func() error {
		ops, ok := src.(client.NodeAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return ops.AddNode(context.Background(), host, name, key, password)
	}, func(err error) {
		f.busy.Set(false)
		switch {
		case err == nil:
			f.open.Set(false)
			f.p.App.Refresh()
		case !f.access.asked(host, err):
			f.err.Set(nui.ErrText(err))
		}
	})
}

func sshDialog(p *nui.Page, open *ui.Signal[bool]) {
	f := &sshForm{p: p, open: open, host: ui.NewSignal(""), name: ui.NewSignal(""), access: newAccess(),
		hosts: ui.NewSignalFunc([]client.SSHHost(nil), nil), picked: ui.NewSignal(client.SSHHost{}), busy: ui.NewSignal(false), err: ui.NewSignal("")}
	ui.Watch(open.Get, func(on, _ bool) {
		if l, ok := p.App.Backend().Source().(client.NodeAPI); on && ok {
			var hosts []client.SSHHost
			run(p, func() (err error) { hosts, err = l.SSHHosts(context.Background()); return err }, func(error) { f.hosts.Set(hosts) })
		}
	})
	typed := func() bool {
		return f.access.step() != "" || f.access.password.Get() != "" || strings.TrimSpace(f.host.Get()) != ""
	}
	nui.Modal(open, nui.T("Add a machine"), 460, func(func()) {
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.DynamicOn(f.access.step, func(step string) {
				switch step {
				case "trust":
					f.access.trustView()
				case "password":
					f.access.passwordView(strings.TrimSpace(f.host.Peek()), f.add)
				default:
					f.fields()
				}
			})
			ui.Show(f.busy, func() { nui.Faint(nui.T("Connecting and installing… up to a minute the first time")) })
			ui.Show(func() bool { return f.err.Get() != "" }, func() { nui.ErrorText(f.err) })
		})
	}, func(done func()) {
		nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).OnClick(done)
		if canMakeHub(p) {
			ui.Show(func() bool { return f.access.step() == "" }, func() {
				nui.Btn(nui.T("Set as Hub…"), "", nui.BtnGhost, nui.BtnMd).Disabled(func() bool { return f.busy.Get() || f.target() == "" }).OnClick(func() {
					done()
					openMakeHub(p, f.target())
				})
			})
		}
		nui.Btn(func() string {
			switch f.access.step() {
			case "trust":
				return nui.T("Trust and add")
			case "password":
				return nui.T("Continue")
			}
			return nui.T("Add")
		}, "", nui.BtnPrimary, nui.BtnMd).Disabled(func() bool {
			return f.busy.Get() || f.target() == "" || f.access.step() == "password" && f.access.password.Get() == ""
		}).OnClick(f.add)
	}, nui.Busy(func() bool { return f.busy.Get() || typed() }))
}

func (f *sshForm) fields() {
	ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		nui.Faint(nui.T("Cannot reach it from here?"))
		nui.Btn(nui.T("Invite it with a code"), "link", nui.BtnGhost, nui.BtnSm).OnClick(func() {
			f.open.Set(false)
			openAdd(f.p, "invite")
		})
	})
	ui.Show(func() bool { return len(f.hosts.Get()) > 0 }, f.configHosts)
	field(nui.T("Host"), func() {
		nui.TextBox(f.host, "user@192.168.1.20").OnSubmit(f.add).AutoFocus().Style(s.Font(nui.Mono))
	})
	field(nui.T("Password, if no SSH key"), func() {
		nui.TextBox(f.access.password, nui.T("Used once to set up a key, not saved")).Password(true)
	})
	field(nui.T("Name (optional)"), func() { nui.TextBox(f.name, "build-server") })
	kit.HowItWorks(nui.T("It joins this network and runs agents for the Hub"),
		nui.T("Paddock connects over SSH, puts itself there and starts its agent service."))
}

// configHosts is the SSH config's hosts: a short list that scrolls,
// filtered by what the Host field holds; each shows where it goes.
func (f *sshForm) configHosts() {
	k := nui.Tok()
	shown := func() []client.SSHHost {
		q := strings.ToLower(strings.TrimSpace(f.host.Get()))
		if h := f.picked.Get(); h.Alias != "" && f.host.Get() == sshTarget(h) {
			q = ""
		}
		var out []client.SSHHost
		for _, h := range f.hosts.Get() {
			if q == "" || strings.Contains(strings.ToLower(h.Alias+" "+h.HostName+" "+h.User), q) {
				out = append(out, h)
			}
		}
		return out
	}
	ui.Column().Style(s.Gap(6)).Children(func() {
		nui.SectLabel(nui.T("From your SSH config"))
		ui.Show(func() bool { return len(shown()) == 0 }, func() { nui.Faint(nui.T("No host in your SSH config matches.")) }, func() {
			kit.Field(nui.Scroll().Style(s.MaxHeight(168)), 8).Style(s.Background(s.Transparent)).Children(func() {
				ui.For(shown, func(h client.SSHHost) string { return h.Alias }, func(h client.SSHHost) {
					on := func() bool { return f.picked.Get().Alias == h.Alias }
					to := ""
					if h.HostName != "" {
						to = sshTarget(h)
					}
					ui.ButtonBase().Style(s.Height(30), s.Padding(0, 10), s.Gap(10), s.Justify(s.Start), s.NoShrink(true), s.Hover(s.Background(k.Hover)),
						s.When(on, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).Label(h.Alias).Children(func() {
						ui.Text(h.Alias).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true))
						ui.Text(to).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					}).OnClick(func() {
						// Host shows where it goes (user@address), Name the
						// config's own name for it.
						f.picked.Set(h)
						f.host.Set(sshTarget(h))
						f.name.Set(h.Alias)
					})
				})
			})
		})
		nui.Faint(func() string { return nui.T("{0} hosts · type in Host to filter", len(f.hosts.Get())) })
	})
}

// sshTarget is where a config host goes, as typed after ssh.
func sshTarget(h client.SSHHost) string {
	switch {
	case h.HostName == "":
		return h.Alias
	case h.User != "":
		return h.User + "@" + h.HostName
	}
	return h.HostName
}

func joinCommand(inv *client.NodeInvite) string {
	cmd := "paddock hub join "
	if inv.Listen != "" {
		cmd += inv.Listen + " "
	}
	return cmd + inv.Code
}

// inviteDialog is the command a machine this one cannot reach joins with.
func inviteDialog(p *nui.Page, open *ui.Signal[bool]) {
	invite := ui.NewSignal[*client.NodeInvite](nil)
	busy, err := ui.NewSignal(true), ui.NewSignal("")
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			return
		}
		src := p.App.Backend().Source()
		var inv *client.NodeInvite
		run(p, func() (err error) {
			ops, ok := src.(client.NodeAPI)
			if !ok {
				return client.ErrUnsupported
			}
			inv, err = ops.InviteNode(context.Background(), "")
			return err
		}, func(e error) {
			if busy.Set(false); e != nil {
				err.Set(nui.ErrText(e))
				return
			}
			invite.Set(inv)
		})
	})
	k, clip := nui.Tok(), ui.Current().Clipboard()
	nui.Modal(open, nui.T("Invite a machine"), 460, func(func()) {
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(nui.T("Run this on the machine to add")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
			ui.Show(busy, func() { nui.Loading() })
			ui.DynamicOn(invite.Get, func(inv *client.NodeInvite) {
				if inv == nil {
					return
				}
				// One line in a box that scrolls sideways: the command is one
				// piece of code, not text to break.
				kit.Well(ui.Column(), 6).Style(s.Overflow(s.Clip)).Children(func() {
					nui.ScrollX(nil).Style(s.Padding(0, 0, nui.ScrollGutter, 0)).Children(func() {
						ui.Text(joinCommand(inv)).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Padding(10, 10, 0, 10)).Selectable()
					})
				})
				line := nui.T("Works once, expires {0}", inv.Expires.Local().Format("15:04"))
				if fp := inv.Fingerprint; fp != "" {
					if len(fp) > 24 {
						fp = fp[:24] + "…"
					}
					line += " · " + nui.T("Hub key {0}", fp)
				}
				nui.Faint(line)
			})
			ui.Show(func() bool { return err.Get() != "" }, func() { nui.ErrorText(err) })
			kit.HowItWorks(nui.T("For a machine this one cannot reach. Install Paddock there and run this command."),
				nui.T("That machine then reaches the Hub by itself and runs agents for it."))
		})
	}, func(done func()) {
		ui.Show(func() bool { return invite.Get() != nil }, func() {
			nui.Btn(nui.T("Copy"), "", nui.BtnDefault, nui.BtnMd).OnClick(func() {
				clip.SetText(joinCommand(invite.Peek()))
				p.App.Toast(nui.T("Copied"))
			})
		})
		nui.Btn(nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).OnClick(done)
	}, nui.Busy(busy))
}
