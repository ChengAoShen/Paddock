// Package settings is the native Settings page (frontend/src/pages/
// settings.tsx): appearance, data source, page updates, the app's own
// updates, approval rules, notifications and privacy.
//
// It is the reference page: copy its patterns.
//
//   - Register the page in init with its route head and English title.
//   - Build from the App's state every frame: p.App.Settings(),
//     p.Workspace(). Change settings with p.App.SaveSettings, act with
//     p.App.Do, read anything else with nui.Load (rules.go).
//   - Keep the page's own state (a busy flag, a form being edited) in a
//     struct held by ui.Local on the page's root element.
//   - Every string goes through nui.T; check the Chinese exists in zh.ts.
//   - Colors, sizes and radii come from nui.Tok(c) and nui's constants.
//   - Optional abilities of the shell are type assertions on
//     p.App.Backend(): hide what is missing.
package settings

import (
	"context"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "settings", Title: "Settings", MaxWidth: 760, View: view})
}

// state is the page's own, kept while it shows (ui.Local).
type state struct {
	busy string // the action running: "check", "now", "rollback", "shell"
	msg  string // its error
	rule *ruleForm
	by   string // the rules shown: "" (all), "agent", "project", "device", "pattern"
}

func view(c *ui.Context, p *nui.Page) {
	root := ui.Column(c)
	st := ui.Local(root, "settings", func() state { return state{} })
	root.Children(func() {
		if !p.Phone {
			nui.PageHead(c, nui.T("Settings"), "", nil)
		} else {
			ui.Text(c, nui.T("Settings")).FontSize(30).Bold().Padding(10, 0, 8, 0)
		}
		appearance(c, p)
		data(c, p)
		pageUpdates(c, p, st)
		if !p.App.Platform().Phone {
			appSection(c, p, st)
		}
		rules(c, p, st)
		notifications(c, p)
		privacy(c, p)
		if st.msg != "" {
			nui.ErrorText(c, st.msg).Margin(12, 0, 0, 0)
		}
		footer(c, p)
	})
}

// run does a shell action off the main thread, noting that it is busy and
// what went wrong (settings.tsx's run).
func run(p *nui.Page, st *state, what string, fn func() error) {
	st.busy, st.msg = what, ""
	go func() {
		err := fn()
		p.App.Update(func() {
			st.busy = ""
			if err != nil {
				st.msg = nui.ErrText(err)
			}
		})
	}()
}

func appearance(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	nui.GroupHead(c, nui.T("Appearance"))
	nui.CardList(c, func() {
		nui.SettingRow(c, nui.T("Theme"), nui.T("The app follows the system unless you choose."), func() {
			theme := s.Theme
			if nui.Seg(c, &theme, nui.Opts("system", nui.T("System"), "light", nui.T("Light"), "dark", nui.T("Dark"))).Changed() {
				p.App.SaveSettings(func(s *nui.Settings) { s.Theme = theme })
			}
		})
		nui.SettingRow(c, nui.T("Accent color"), nui.T("Buttons, selection and the lead's ring."), func() {
			accentSwatches(c, p, s.Accent)
		})
		nui.SettingRow(c, nui.T("Language"), nui.T("Follows the system unless you choose."), func() {
			lang := s.Language
			if lang == "" {
				lang = "system"
			}
			opts := []nui.Option{{Value: "system", Label: nui.T("System")}, {Value: "en", Label: "English"}, {Value: "zh", Label: "简体中文"}}
			if nui.Dropdown(c, &lang, opts, nui.DropdownOpts{}).Changed() {
				if lang == "system" {
					lang = ""
				}
				p.App.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			}
		})
	})
}

// accentSwatches are the accent choices as round swatches, the chosen one
// ringed.
func accentSwatches(c *ui.Context, p *nui.Page, chosen string) {
	k := nui.Tok(c)
	if chosen == "" {
		chosen = nui.DefaultAccent
	}
	ui.Row(c).Gap(8).Children(func() {
		for _, a := range nui.Accents {
			hex := a.Hex
			on := strings.EqualFold(chosen, hex)
			b := ui.ButtonBase(c.Key(hex)).Size(22, 22).Radius(11).Background(nui.ParseHex(hex, k.Accent)).
				Label(nui.T(a.Name)).Tooltip(nui.T(a.Name))
			if on {
				// The ring: the panel's color, then the accent's (box-shadow
				// 0 0 0 2px glass, 0 0 0 4px accent).
				b.Shadow(0, 0, 0, 4, nui.ParseHex(hex, k.Accent)).Shadow(0, 0, 0, 2, k.SheetBG)
			} else {
				b.InsetShadow(0, 0, 0, 1, ui.RGBA(0, 0, 0, .12))
			}
			if b.Clicked() {
				p.App.SaveSettings(func(s *nui.Settings) { s.Accent = hex })
			}
		}
	})
}

func data(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	pf := p.App.Platform()
	nui.GroupHead(c, nui.T("Data"))
	nui.CardList(c, func() {
		sub := nui.T("A paired Hub, through the local network, a private network or the relay.")
		switch s.Source {
		case "mock":
			sub = nui.T("A sample workspace that moves on its own: nothing runs.")
		case "live":
			sub = nui.T("This machine's gateway (3535) and agentd (3536).")
		}
		nui.SettingRow(c, nui.T("Source"), sub, func() {
			var opts []nui.Option
			if pf.Sample || s.Source == "mock" {
				opts = append(opts, nui.Option{Value: "mock", Label: nui.T("Sample")})
			}
			if !pf.Phone && !pf.Browser {
				opts = append(opts, nui.Option{Value: "live", Label: nui.T("This machine")})
			}
			if !pf.Browser {
				opts = append(opts, nui.Option{Value: "hub", Label: nui.T("Paired Hub")})
			}
			src := s.Source
			if nui.Seg(c, &src, opts).Changed() {
				p.App.SetSource(src)
			}
		})
	})
}

func pageUpdates(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	s := p.App.Settings()
	pu, has := p.App.Backend().(nui.PageUpdates)
	var ps nui.PagesStatus
	if has {
		ps = pu.PagesStatus()
	}
	nui.GroupHead(c, nui.T("Page updates"))
	nui.CardList(c, func() {
		title := nui.T("Pages {0}", orDash(ps.Serving))
		sub := nui.T("The screens are a signed bundle that updates without reinstalling.")
		if has {
			parts := []string{nui.T("Built in {0}", ps.Builtin)}
			if ps.Previous != "" {
				parts = append(parts, nui.T("previous {0}", ps.Previous))
			}
			if !ps.Checked.IsZero() {
				parts = append(parts, nui.T("checked {0}", nui.AgoText(ps.Checked)))
			}
			if ps.LastRolledBack != "" {
				parts = append(parts, nui.T("{0} did not start and was rolled back", ps.LastRolledBack))
			}
			sub = strings.Join(parts, " · ")
		}
		nui.SettingRow(c, title, sub, func() {
			if ps.Pending != "" {
				if nui.Btn(c, nui.T("Update to {0} now", ps.Pending), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
					run(p, st, "now", pu.UpdatePagesNow)
				}
				return
			}
			b := nui.Btn(c, nui.T("Check now"), "", nui.BtnDefault, nui.BtnSm).Disabled(!has || st.busy != "")
			if b.Clicked() && has {
				run(p, st, "check", func() error { _, err := pu.CheckPages(context.Background()); return err })
			}
		})
		if ps.PendingNotes != "" {
			ui.Text(c, ps.PendingNotes).FontSize(nui.FSSm).TextColor(k.Text2).Padding(8, 14)
		}
		nui.SettingRow(c, nui.T("Channel"), nui.T("Beta gets new screens first."), func() {
			ch := s.PagesChannel
			if nui.Seg(c, &ch, nui.Opts("stable", nui.T("Stable"), "beta", nui.T("Beta"))).Changed() {
				p.App.SaveSettings(func(s *nui.Settings) { s.PagesChannel = ch })
			}
		})
		nui.SettingRow(c, nui.T("Download updates automatically"),
			nui.T("A new version switches on the next start, or when you choose. If it fails to start it goes back on its own."), func() {
				on := s.AutoUpdatePages
				if nui.Toggle(c, &on).Changed() {
					p.App.SaveSettings(func(s *nui.Settings) { s.AutoUpdatePages = on })
				}
			})
		if ps.Previous != "" {
			nui.SettingRow(c, nui.T("Go back to the previous version"), ps.Previous, func() {
				if nui.Btn(c, nui.T("Roll back"), "arrow.uturn.backward", nui.BtnDefault, nui.BtnSm).Clicked() {
					run(p, st, "rollback", pu.RollbackPages)
				}
			})
		}
		if ps.LastError != "" {
			msg, col := ps.LastError, k.RedFG
			if offline(ps.LastError) {
				msg, col = nui.T("The update server is not reachable now; the app keeps the pages it has."), k.Text2
			}
			ui.Text(c, msg).FontSize(nui.FSSm).TextColor(col).Padding(8, 14)
		}
	})
}

func offline(err string) bool {
	for _, s := range []string{"no such host", "dial tcp", "timeout", "offline"} {
		if strings.Contains(err, s) {
			return true
		}
	}
	return false
}

func orDash(s string) string {
	if s == "" {
		return "native"
	}
	return s
}

func appSection(c *ui.Context, p *nui.Page, st *state) {
	up, has := p.App.Backend().(nui.ShellUpdates)
	nui.GroupHead(c, nui.T("App"))
	nui.CardList(c, func() {
		nui.SettingRow(c, "Paddock "+p.App.Platform().ShellVersion,
			nui.T("The app itself (window, sidebar, terminal) updates from paddock.ing, signed."), func() {
				if nui.Btn(c, nui.T("Check for updates"), "", nui.BtnDefault, nui.BtnSm).Disabled(!has).Clicked() && has {
					run(p, st, "shell", up.CheckShellUpdate)
				}
			})
	})
}

func notifications(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	nui.GroupHead(c, nui.T("Notifications"))
	nui.CardList(c, func() {
		row := func(label string, v bool, set func(*nui.NotifySettings, bool)) {
			nui.SettingRow(c.Key(label), nui.T(label), "", func() {
				on := v
				if nui.Toggle(c, &on).Changed() {
					p.App.SaveSettings(func(s *nui.Settings) { set(&s.Notify, on) })
				}
			})
		}
		row("An agent needs approval", s.Notify.Approvals, func(n *nui.NotifySettings, v bool) { n.Approvals = v })
		row("A task finished", s.Notify.Done, func(n *nui.NotifySettings, v bool) { n.Done = v })
		row("An agent stopped with an error", s.Notify.Errors, func(n *nui.NotifySettings, v bool) { n.Errors = v })
		row("A subscription is nearly used up", s.Notify.Quota, func(n *nui.NotifySettings, v bool) { n.Quota = v })
		row("An agent messages you", s.Notify.Mentions, func(n *nui.NotifySettings, v bool) { n.Mentions = v })
	})
}

func privacy(c *ui.Context, p *nui.Page) {
	s := p.App.Settings()
	nui.GroupHead(c, nui.T("Privacy"))
	nui.CardList(c, func() {
		nui.SettingRow(c, nui.T("Mask secrets before they reach a vendor"),
			nui.T("Keys, tokens and personal data in prompts are replaced with placeholders by the gateway."), func() {
				on := s.Mask
				if nui.Toggle(c, &on).Changed() {
					p.App.SaveSettings(func(s *nui.Settings) { s.Mask = on })
				}
			})
		if !p.App.Platform().Phone {
			nui.SettingRow(c, nui.T("Share the gateway on the local network"),
				nui.T("Other machines can use your subscriptions through this one."), func() {
					on := s.GatewayLAN
					if nui.Toggle(c, &on).Changed() {
						p.App.SaveSettings(func(s *nui.Settings) { s.GatewayLAN = on })
					}
				})
		}
	})
}

func footer(c *ui.Context, p *nui.Page) {
	pages := "native"
	if pu, ok := p.App.Backend().(nui.PageUpdates); ok {
		pages = orDash(pu.PagesStatus().Serving)
	}
	pf := p.App.Platform()
	os := pf.OS
	if os == "" {
		os = runtime.GOOS
	}
	nui.Faint(c, nui.T("Pages {0} · shell {1} · {2}", pages, pf.ShellVersion, os)).Margin(18, 4)
}
