package devices

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ── Adding a machine ────────────────────────────────────────

// addState is AddNode's: an SSH host the Hub deploys agentd to, or an
// invite code for a machine that dials in.
type addState struct {
	ssh, invite bool
	host, name  string
	trustHost   string
	fingerprint string
	// password: the host refused every key; asked once to install the
	// Hub's own key there, never stored.
	needPassword, refused bool
	password              string
	// hosts: the Hub's ssh config, offered to pick from; picked is the
	// one chosen (its alias is what connects, keeping its config).
	hosts       []client.SSHHost
	hostsLoaded bool
	picked      *client.SSHHost
	inv         *client.NodeInvite
	busy        bool
	err         string
}

// addNodeButtons is Add a computer: over SSH, or (from its sheet) with an
// invite code for one this computer cannot reach.
func addNodeButtons(c *ui.Context, p *nui.Page, st *state, away bool) {
	if nui.Btn(c, nui.T("Add a machine"), "plus", nui.BtnDefault, nui.BtnSm).Disabled(away).Clicked() && !away {
		st.add = addState{ssh: true}
	}
}

func makeInvite(p *nui.Page, st *state) {
	st.add = addState{invite: true, busy: true}
	a := &st.add
	name := strings.TrimSpace(a.name)
	src := p.App.Backend().Source()
	go func() {
		var inv *client.NodeInvite
		err := client.ErrUnsupported
		if ops, ok := src.(client.NodeAPI); ok {
			inv, err = ops.InviteNode(context.Background(), name)
		}
		p.App.Update(func() {
			a.busy = false
			if err != nil {
				a.err = nui.ErrText(err)
				return
			}
			a.inv = inv
		})
	}()
}

func joinCommand(inv *client.NodeInvite) string {
	s := "paddock node join "
	if inv.Listen != "" {
		s += inv.Listen + " "
	}
	return s + inv.Code
}

func addNodeDialogs(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	a := &st.add
	// /devices?rename=<id> (a deep link) opens the rename sheet.
	if q := p.Query("rename"); q != "" && q != st.renameAsked && p.App.Workspace() != nil {
		st.renameAsked = q
		for _, d := range p.App.Workspace().Devices {
			id := strings.TrimPrefix(d.ID, "node:")
			if d.Kind == "hub" {
				id = "local"
			}
			if id == q {
				st.rename, st.renameTo = q, d.Name
			}
		}
		p.Replace("/devices")
	} else if q == "" {
		st.renameAsked = ""
	}
	// /devices?add=ssh (the sidebar's Add a machine over SSH) opens the form.
	if q := p.Query("add"); q != st.asked {
		st.asked = q
		switch q {
		case "ssh":
			st.add = addState{ssh: true}
		case "invite":
			makeInvite(p, st)
		}
	}
	closed := func() {
		st.add = addState{}
		if st.asked != "" {
			st.asked = ""
			p.Replace("/devices")
		}
	}
	add := func(fp string) {
		a.busy, a.err = true, ""
		host, name := strings.TrimSpace(a.host), strings.TrimSpace(a.name)
		if a.picked != nil && host == sshTarget(*a.picked) {
			host = a.picked.Alias // connects through its config entry: keys, port, jumps
		}
		p.App.Do(func(ctx context.Context, s client.Source) error {
			ops, ok := s.(client.NodeAPI)
			if !ok {
				p.App.Update(func() { a.busy = false })
				return client.ErrUnsupported
			}
			err := ops.AddNode(ctx, host, name, fp, a.password)
			var pe *client.PasswordError
			if errors.As(err, &pe) {
				p.App.Update(func() {
					a.busy, a.err = false, ""
					a.needPassword, a.refused, a.password = true, pe.Refused, ""
				})
				return nil
			}
			var uh *client.UnknownHostError
			if errors.As(err, &uh) {
				p.App.Update(func() {
					a.busy, a.trustHost, a.fingerprint = false, uh.Host, uh.Fingerprint
					if a.trustHost == "" {
						a.trustHost = host
					}
				})
				return nil
			}
			p.App.Update(func() {
				a.busy = false
				if err != nil {
					a.err = nui.ErrText(err)
				} else {
					closed()
				}
			})
			return nil
		}, nil)
	}
	if a.ssh {
		open := true
		nui.SheetDialog(c, &open, nui.T("Add a machine"), 460, func() {
			ui.Column(c).Gap(12).Children(func() {
				switch {
				case a.fingerprint != "" && !a.needPassword:
					ui.Text(c, nui.T("First time connecting to {0}. Check that the host shows this fingerprint:", a.trustHost)).
						FontSize(nui.FSSm).TextColor(k.Text)
					ui.Text(c, a.fingerprint).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Padding(8).Radius(6).Background(k.Well).Selectable()
					kit.HowItWorks(c, nui.T("To see it, run on the host: {0}", "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub"))
				case a.needPassword:
					ui.Text(c, nui.T("{0} did not accept your SSH keys. Enter its password once to install a key. It is not saved.", strings.TrimSpace(a.host))).
						FontSize(nui.FSSm).TextColor(k.Text)
					ui.Column(c).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Password"))
						if nui.TextBox(c, &a.password, "").Password().AutoFocus().Submitted() && a.password != "" && !a.busy {
							add(a.fingerprint)
						}
					})
					if a.refused {
						nui.ErrorText(c, nui.T("Wrong password, try again."))
					}
				default:
					ui.Row(c.Key("f:invite")).Gap(6).AlignItems(ui.Center).Children(func() {
						nui.Faint(c, nui.T("Cannot reach it from here?"))
						if nui.Btn(c, nui.T("Invite it with a code"), "link", nui.BtnGhost, nui.BtnSm).Clicked() {
							makeInvite(p, st)
						}
					})
					if !a.hostsLoaded {
						a.hostsLoaded = true
						src := p.App.Backend().Source()
						go func() {
							var hs []client.SSHHost
							if l, ok := src.(client.NodeAPI); ok {
								hs, _ = l.SSHHosts(context.Background())
							}
							p.App.Update(func() { a.hosts = hs })
						}()
					}
					if len(a.hosts) > 0 {
						ui.Column(c.Key("f:hosts")).Gap(6).Children(func() {
							nui.SectLabel(c, nui.T("From your SSH config"))
							// A short list that scrolls, filtered by what the
							// Host field holds; each shows where it goes.
							q := strings.ToLower(strings.TrimSpace(a.host))
							if a.picked != nil && a.host == sshTarget(*a.picked) {
								q = ""
							}
							var shown []client.SSHHost
							for _, h := range a.hosts {
								if q == "" || strings.Contains(strings.ToLower(h.Alias+" "+h.HostName+" "+h.User), q) || h.Alias == a.host {
									shown = append(shown, h)
								}
							}
							if len(shown) == 0 {
								nui.Faint(c, nui.T("No host in your SSH config matches."))
								return
							}
							nui.Scroll(c).MaxHeight(168).Radius(8).Border(1, k.FieldBorder).Children(func() {
								for _, h := range shown {
									to := h.HostName
									if h.User != "" && to != "" {
										to = h.User + "@" + to
									}
									row := ui.ButtonBase(c.Key("h:"+h.Alias)).Height(30).Padding(0, 10).Gap(10).Justify(ui.Start).Label(h.Alias)
									if a.picked != nil && a.picked.Alias == h.Alias {
										row.Background(k.AccentSoft)
									} else if row.Hovered() {
										row.Background(k.Hover)
									}
									row.Children(func() {
										ui.Text(c, h.Alias).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(0)
										ui.Text(c, to).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1).MinWidth(0)
									})
									if row.Clicked() {
										// Host shows where it goes (user@address), Name
										// the config's own name for it.
										h := h
										a.picked = &h
										a.host = sshTarget(h)
										a.name = h.Alias
									}
								}
							})
							nui.Faint(c, nui.T("{0} hosts · type in Host to filter", len(a.hosts)))
						})
					}
					ui.Column(c.Key("f:host")).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Host"))
						if nui.TextBox(c, &a.host, "user@192.168.1.20").Font(nui.Mono).AutoFocus().Submitted() && strings.TrimSpace(a.host) != "" && !a.busy {
							add("")
						}
					})
					ui.Column(c.Key("f:pw")).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Password, if no SSH key"))
						nui.TextBox(c, &a.password, nui.T("Used once to set up a key, not saved")).Password()
					})
					ui.Column(c.Key("f:name")).Gap(4).Children(func() {
						nui.SectLabel(c, nui.T("Name (optional)"))
						nui.TextBox(c, &a.name, "build-server")
					})
					kit.HowItWorks(c,
						nui.T("It joins this network and runs agents for the Hub"),
						nui.T("Paddock connects over SSH, puts itself there and starts its agent service."))
				}
				if a.busy {
					nui.Faint(c, nui.T("Connecting and installing… up to a minute the first time"))
				}
				if a.err != "" {
					nui.ErrorText(c, a.err)
				}
			})
		}, func() {
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				open = false
			}
			switch {
			case a.needPassword:
				ok := a.password != "" && !a.busy
				if nui.Btn(c, nui.T("Continue"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
					add(a.fingerprint)
				}
			case a.fingerprint != "":
				if nui.Btn(c, nui.T("Trust and add"), "", nui.BtnPrimary, nui.BtnMd).Disabled(a.busy).Clicked() && !a.busy {
					add(a.fingerprint)
				}
			default:
				ok := strings.TrimSpace(a.host) != "" && !a.busy
				if canMakeHub(p) && nui.Btn(c, nui.T("Set as Hub…"), "", nui.BtnGhost, nui.BtnMd).Disabled(!ok).Clicked() && ok {
					host := strings.TrimSpace(a.host)
					if a.picked != nil && host == sshTarget(*a.picked) {
						host = a.picked.Alias
					}
					closed()
					openMakeHub(st, host)
					return
				}
				if nui.Btn(c, nui.T("Add"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ok).Clicked() && ok {
					add("")
				}
			}
		}, nui.Busy(a.busy || a.fingerprint != "" || a.password != "" || strings.TrimSpace(a.host) != ""))
		if !open {
			closed()
		}
	}
	if a.invite {
		open := true
		nui.SheetDialog(c, &open, nui.T("Invite a machine"), 460, func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, nui.T("Run this on the machine to add")).FontSize(nui.FSSm).TextColor(k.Text2)
				if a.busy {
					nui.Loading(c)
				}
				if inv := a.inv; inv != nil {
					// One line in a box that scrolls sideways: the command is
					// one piece of code, not text to break.
					ui.Column(c).Radius(6).Background(k.Well).Clip().Children(func() {
						nui.ScrollX(c, nil).PaddingBottom(nui.ScrollGutter).Children(func() {
							ui.Text(c, joinCommand(inv)).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Padding(10, 10, 0, 10).Selectable()
						})
					})
					line := nui.T("Works once, expires {0}", inv.Expires.Local().Format("15:04"))
					if inv.Fingerprint != "" {
						fp := inv.Fingerprint
						if len(fp) > 24 {
							fp = fp[:24] + "…"
						}
						line += " · " + nui.T("Hub key {0}", fp)
					}
					nui.Faint(c, line)
				}
				if a.err != "" {
					nui.ErrorText(c, a.err)
				}
				kit.HowItWorks(c, nui.T("For a machine this one cannot reach. Install Paddock there and run this command."),
					nui.T("That machine then reaches the Hub by itself and runs agents for it."))
			})
		}, func() {
			if inv := a.inv; inv != nil && nui.Btn(c, nui.T("Copy"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
				c.WriteClipboard(joinCommand(inv))
				p.App.Toast(nui.T("Copied"))
			}
			if nui.Btn(c, nui.T("Done"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
				open = false
			}
		}, nui.Busy(a.busy))
		if !open {
			closed()
		}
	}
}

// sshTarget is where a config host goes, as typed after ssh.
func sshTarget(h client.SSHHost) string {
	t := h.HostName
	if t == "" {
		return h.Alias
	}
	if h.User != "" {
		t = h.User + "@" + t
	}
	return t
}
